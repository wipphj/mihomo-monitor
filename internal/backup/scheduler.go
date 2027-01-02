package backup

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Scheduler 按 cron 表达式周期执行备份。
type Scheduler struct {
	cron *cron.Cron
}

// NewScheduler 校验 cron 表达式并创建调度器。
func NewScheduler(m *Manager, expr string) (*Scheduler, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("backup.cron 不能为空")
	}
	schedule, err := cron.ParseStandard(expr)
	if err != nil {
		return nil, fmt.Errorf("解析 backup.cron 失败: %w", err)
	}
	c := cron.New(cron.WithLocation(time.Local))
	c.Schedule(schedule, cron.FuncJob(func() {
		if _, err := m.Run(); err != nil {
			if errors.Is(err, ErrAlreadyRunning) {
				log.Printf("[backup] 上一次备份仍在进行，跳过本次")
				return
			}
			log.Printf("[backup] 定时备份失败: %v", err)
		}
	}))
	return &Scheduler{cron: c}, nil
}

// Start 启动后台调度。
func (s *Scheduler) Start() { s.cron.Start() }

// Stop 停止调度并等待正在运行的备份结束（最多等待 30 秒）。
func (s *Scheduler) Stop() {
	ctx := s.cron.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
		log.Printf("[backup] 等待正在运行的备份结束超时")
	}
}
