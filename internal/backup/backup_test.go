package backup

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode = WAL;"); err != nil {
		t.Fatalf("启用 WAL 失败: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE records (id INTEGER PRIMARY KEY, payload TEXT NOT NULL);`); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	for i := 0; i < 200; i++ {
		if _, err := db.Exec(`INSERT INTO records (payload) VALUES (?)`, fmt.Sprintf("row-%d", i)); err != nil {
			t.Fatalf("插入数据失败: %v", err)
		}
	}
	return db
}

func TestManagerRunProducesConsistentSnapshot(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mihomo_monitor.db")
	live := createTestDB(t, dbPath)
	defer live.Close()

	mgr, err := NewManager(Options{
		DBPath:    dbPath,
		Dir:       filepath.Join(dir, "backup"),
		KeepDays:  7,
		KeepFiles: 0,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	fixedNow := time.Date(2027, 1, 2, 3, 0, 0, 0, time.Local)
	mgr.now = func() time.Time { return fixedNow }

	out, err := mgr.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := filepath.Join(dir, "backup", "mihomo_monitor-20270102-030000.db"); out != want {
		t.Fatalf("备份路径 = %q, want %q", out, want)
	}

	// 源库在备份后继续写入，验证备份文件不受影响且内容完整
	if _, err := live.Exec(`INSERT INTO records (payload) VALUES ('after-backup')`); err != nil {
		t.Fatalf("源库后续写入失败: %v", err)
	}

	bk, err := sql.Open("sqlite", "file:"+out+"?mode=ro")
	if err != nil {
		t.Fatalf("打开备份失败: %v", err)
	}
	defer bk.Close()
	var integrity string
	if err := bk.QueryRow("PRAGMA integrity_check;").Scan(&integrity); err != nil {
		t.Fatalf("integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("integrity_check = %q, want ok", integrity)
	}
	var count int
	if err := bk.QueryRow("SELECT COUNT(*) FROM records;").Scan(&count); err != nil {
		t.Fatalf("统计备份行数失败: %v", err)
	}
	if count != 200 {
		t.Fatalf("备份行数 = %d, want 200", count)
	}
}

func TestManagerRunPrunesOldBackups(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mihomo_monitor.db")
	live := createTestDB(t, dbPath)
	defer live.Close()

	backupDir := filepath.Join(dir, "backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixedNow := time.Date(2027, 1, 2, 3, 0, 0, 0, time.Local)
	oldNames := []string{
		"mihomo_monitor-20270101-030000.db", // 1 天前
		"mihomo_monitor-20261231-030000.db", // 2 天前
		"mihomo_monitor-20261223-030000.db", // 10 天前
		"mihomo_monitor-20261203-030000.db", // 30 天前
	}
	for _, name := range oldNames {
		if err := os.WriteFile(filepath.Join(backupDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 无关文件不应被清理
	unrelated := filepath.Join(backupDir, "other.db")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(Options{
		DBPath:    dbPath,
		Dir:       backupDir,
		KeepDays:  7,
		KeepFiles: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	mgr.now = func() time.Time { return fixedNow }
	if _, err := mgr.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}

	remaining := map[string]bool{}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		remaining[e.Name()] = true
	}
	// 保留最新 2 份（本次 + 1 天前），其余旧备份删除；无关文件保留
	want := []string{
		"mihomo_monitor-20270102-030000.db",
		"mihomo_monitor-20270101-030000.db",
		"other.db",
	}
	if len(remaining) != len(want) {
		t.Fatalf("剩余文件 = %v, want %v", remaining, want)
	}
	for _, name := range want {
		if !remaining[name] {
			t.Errorf("应保留文件 %s 被删除，剩余=%v", name, remaining)
		}
	}
}

func TestNewSchedulerRejectsInvalidCron(t *testing.T) {
	mgr, err := NewManager(Options{DBPath: "/tmp/x.db"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewScheduler(mgr, "not a cron"); err == nil {
		t.Fatal("非法 cron 表达式应返回错误")
	}
	if _, err := NewScheduler(mgr, "0 3 * * *"); err != nil {
		t.Fatalf("合法 cron 表达式不应报错: %v", err)
	}
	if _, err := NewScheduler(mgr, "@daily"); err != nil {
		t.Fatalf("@daily 描述符不应报错: %v", err)
	}
}
