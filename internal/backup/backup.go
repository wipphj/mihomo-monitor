package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

const (
	backupTimeLayout = "20060102-150405"
	staleTempAge     = time.Hour
)

// ErrAlreadyRunning 表示上一次备份尚未结束。
var ErrAlreadyRunning = errors.New("上一次备份仍在进行")

// Options 描述 SQLite 备份参数。
type Options struct {
	DBPath    string
	Dir       string
	KeepDays  int
	KeepFiles int
}

// Manager 负责生成 SQLite 一致性快照并清理过期备份。
type Manager struct {
	opts    Options
	prefix  string
	running atomic.Bool
	now     func() time.Time
}

// NewManager 创建备份管理器。
func NewManager(opts Options) (*Manager, error) {
	if strings.TrimSpace(opts.DBPath) == "" {
		return nil, fmt.Errorf("db_path 不能为空")
	}
	if strings.TrimSpace(opts.Dir) == "" {
		opts.Dir = filepath.Join(filepath.Dir(opts.DBPath), "backup")
	}
	base := filepath.Base(opts.DBPath)
	prefix := strings.TrimSuffix(base, filepath.Ext(base))
	if prefix == "" || prefix == "." {
		prefix = "mihomo_monitor"
	}
	return &Manager{
		opts:   opts,
		prefix: prefix,
		now:    time.Now,
	}, nil
}

// Dir 返回备份目录。
func (m *Manager) Dir() string { return m.opts.Dir }

// Run 执行一次备份并清理过期文件，返回最终备份文件路径。
func (m *Manager) Run() (string, error) {
	if !m.running.CompareAndSwap(false, true) {
		return "", ErrAlreadyRunning
	}
	defer m.running.Store(false)

	if err := os.MkdirAll(m.opts.Dir, 0o755); err != nil {
		return "", fmt.Errorf("创建备份目录失败: %w", err)
	}
	if err := m.checkFreeSpace(); err != nil {
		return "", err
	}

	now := m.now()
	finalName := fmt.Sprintf("%s-%s.db", m.prefix, now.Format(backupTimeLayout))
	finalPath := filepath.Join(m.opts.Dir, finalName)
	tmpPath := filepath.Join(m.opts.Dir, "."+finalName+".tmp")
	_ = os.Remove(tmpPath)

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&mode=ro", m.opts.DBPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "", fmt.Errorf("打开源数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()

	start := time.Now()
	if _, err := db.Exec("VACUUM INTO ?", tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("VACUUM INTO 失败: %w", err)
	}
	fi, err := os.Stat(tmpPath)
	if err != nil || fi.Size() == 0 {
		_ = os.Remove(tmpPath)
		if err != nil {
			return "", fmt.Errorf("备份文件不存在: %w", err)
		}
		return "", fmt.Errorf("备份文件为空")
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("重命名备份文件失败: %w", err)
	}

	log.Printf("[backup] 备份成功: %s (%.2f MB, 耗时 %s)",
		finalPath, float64(fi.Size())/(1024*1024), time.Since(start).Round(time.Millisecond))

	if err := m.prune(); err != nil {
		log.Printf("[backup] 清理旧备份失败: %v", err)
	}
	return finalPath, nil
}

// checkFreeSpace 在支持 statfs 的平台上检查目标目录剩余空间；
// 至少需要能容纳当前数据库（含 WAL）并留出 1MB 余量。
func (m *Manager) checkFreeSpace() error {
	info, err := os.Stat(m.opts.DBPath)
	if err != nil {
		// 源库不存在时交给 VACUUM INTO 报错
		return nil
	}
	need := uint64(info.Size())
	if walInfo, err := os.Stat(m.opts.DBPath + "-wal"); err == nil {
		need += uint64(walInfo.Size())
	}
	need += 1 << 20
	avail, ok := diskFreeBytes(m.opts.Dir)
	if !ok {
		return nil
	}
	if avail < need {
		return fmt.Errorf("备份目录剩余空间不足: 需要约 %d MB，可用 %d MB", (need+1<<20-1)/(1<<20), avail/(1<<20))
	}
	return nil
}

func (m *Manager) prune() error {
	entries, err := os.ReadDir(m.opts.Dir)
	if err != nil {
		return err
	}
	type item struct {
		path string
		ts   time.Time
	}
	now := m.now()
	var items []item
	backupPrefix := m.prefix + "-"
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "."+backupPrefix) && strings.HasSuffix(name, ".tmp") {
			if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > staleTempAge {
				if err := os.Remove(filepath.Join(m.opts.Dir, name)); err == nil {
					log.Printf("[backup] 已清理残留临时文件: %s", name)
				}
			}
			continue
		}
		if !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, ".db") {
			continue
		}
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, backupPrefix), ".db")
		ts, err := time.ParseInLocation(backupTimeLayout, stamp, time.Local)
		if err != nil {
			continue
		}
		items = append(items, item{path: filepath.Join(m.opts.Dir, name), ts: ts})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ts.After(items[j].ts) })

	for i, it := range items {
		remove := false
		if m.opts.KeepFiles > 0 && i >= m.opts.KeepFiles {
			remove = true
		}
		if m.opts.KeepDays > 0 && now.Sub(it.ts) > time.Duration(m.opts.KeepDays)*24*time.Hour {
			remove = true
		}
		if !remove {
			continue
		}
		if err := os.Remove(it.path); err != nil {
			log.Printf("[backup] 清理旧备份失败 %s: %v", filepath.Base(it.path), err)
			continue
		}
		log.Printf("[backup] 已清理旧备份: %s", filepath.Base(it.path))
	}
	return nil
}
