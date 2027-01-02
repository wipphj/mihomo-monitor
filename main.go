package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"mihomo-monitor/internal/api"
	"mihomo-monitor/internal/backup"
	"mihomo-monitor/internal/collector"
	"mihomo-monitor/internal/store"
	"mihomo-monitor/web"
)

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("[main] 加载配置失败: %v", err)
	}

	st, err := store.Open(store.Options{
		DBPath:        cfg.DBPath,
		CacheSizeKB:   cfg.CacheSizeKB,
		MmapSizeMB:    cfg.MmapSizeMB,
		DeviceAliases: cfg.DeviceAliases,
	})
	if err != nil {
		log.Fatalf("[main] 初始化数据库失败: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("[main] 关闭数据库异常: %v", err)
		}
	}()

	if err := st.CleanupTTL(
		cfg.RetentionDays.Sessions,
		cfg.RetentionDays.Minute,
		cfg.RetentionDays.Hour,
		cfg.RetentionDays.Day,
	); err != nil {
		log.Printf("[main] 启动 TTL 清理失败: %v", err)
	}

	client := collector.NewClient(cfg.MihomoAPI, cfg.MihomoUnixSocket, cfg.MihomoSecret)
	col := collector.NewCollector(client, st, cfg.PollIntervalMs, cfg.metaDuration(), cfg.DeviceAliases)

	// 可选的定时 SQLite 备份（独立只读连接 VACUUM INTO）
	if cfg.Backup.Enabled {
		mgr, err := backup.NewManager(backup.Options{
			DBPath:    cfg.DBPath,
			Dir:       cfg.Backup.Dir,
			KeepDays:  cfg.Backup.KeepDays,
			KeepFiles: cfg.Backup.KeepFiles,
		})
		if err != nil {
			log.Fatalf("[main] 初始化备份管理器失败: %v", err)
		}
		scheduler, err := backup.NewScheduler(mgr, cfg.Backup.Cron)
		if err != nil {
			log.Fatalf("[main] 初始化备份调度失败: %v", err)
		}
		scheduler.Start()
		defer scheduler.Stop()
		log.Printf("[backup] 定时备份已启用: cron=%q dir=%s keep_days=%d keep_files=%d", cfg.Backup.Cron, mgr.Dir(), cfg.Backup.KeepDays, cfg.Backup.KeepFiles)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. WebSocket 每秒采集 /connections 增量
	go col.RunConnections(ctx)

	// 2. 定期拉取只读核心状态（版本、内存、规则数、节点历史延迟）
	go col.RunMetaPoller(ctx)

	// 3. 每 5s/10s 批量 Flush 内存聚合桶到 SQLite
	go func() {
		ticker := time.NewTicker(cfg.flushDuration())
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := col.Flush(); err != nil {
					log.Printf("[flush] 写入 SQLite 失败: %v", err)
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// 4. 每 5 分钟做一次轻量 WAL checkpoint，控制路由器上 WAL 文件峰值
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := st.WALCheckpoint(); err != nil {
					log.Printf("[wal] passive checkpoint 失败: %v", err)
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// 5. 每小时执行一次分层 TTL 清理
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := st.CleanupTTL(
					cfg.RetentionDays.Sessions,
					cfg.RetentionDays.Minute,
					cfg.RetentionDays.Hour,
					cfg.RetentionDays.Day,
				); err != nil {
					log.Printf("[ttl] 清理失败: %v", err)
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	staticFS, err := web.StaticFS()
	if err != nil {
		log.Fatalf("[main] 加载内置前端资源失败: %v", err)
	}
	srv := &http.Server{
		Addr:         cfg.ListenAddr,
		Handler:      api.NewServer(st, col, staticFS, cfg.BasePath).Handler(),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("[main] mihomo-monitor 已启动: http://%s%s/ (db=%s, flush=%ds)", cfg.ListenAddr, cfg.BasePath, cfg.DBPath, cfg.FlushIntervalSec)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[main] HTTP 服务异常退出: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("[main] 收到信号 %v，准备优雅退出...", sig)

	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)

	if err := col.Flush(); err != nil {
		log.Printf("[main] 退出前 final flush 失败: %v", err)
	} else {
		log.Printf("[main] 退出前数据已 flush 完成")
	}
}
