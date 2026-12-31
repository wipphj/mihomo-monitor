package store

import "testing"

func TestResolveDeviceName(t *testing.T) {
	s := &Store{deviceAliases: map[string]string{
		"192.168.123.8": "HP66 笔记本",
		"192.168.123.9": "",
	}}
	cases := []struct {
		name   string
		srcIP  string
		dbName string
		want   string
	}{
		{"db_name 优先", "192.168.123.8", "旧名称", "旧名称"},
		{"db_name 为空时回退 alias", "192.168.123.8", "", "HP66 笔记本"},
		{"alias 为空视为无映射", "192.168.123.9", "", ""},
		{"均无映射返回空", "192.168.123.200", "", ""},
		{"未配置 alias 返回空", "192.168.123.201", "", ""},
	}
	for _, tc := range cases {
		if got := s.resolveDeviceName(tc.srcIP, tc.dbName); got != tc.want {
			t.Errorf("%s: resolveDeviceName(%q, %q) = %q, want %q", tc.name, tc.srcIP, tc.dbName, got, tc.want)
		}
	}
}
