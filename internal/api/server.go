package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mihomo-monitor/internal/collector"
	"mihomo-monitor/internal/store"
)

type Server struct {
	store     *store.Store
	collector *collector.Collector
	staticFS  fs.FS
	basePath  string
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

func NewServer(st *store.Store, col *collector.Collector, staticFS fs.FS, basePath string) *Server {
	return &Server{
		store:     st,
		collector: col,
		staticFS:  staticFS,
		basePath:  normalizeBasePath(basePath),
	}
}

func (s *Server) Handler() http.Handler {
	sub := http.NewServeMux()
	sub.HandleFunc("/api/health", s.handleHealth)
	sub.HandleFunc("/api/overview", s.handleOverview)
	sub.HandleFunc("/api/ranking", s.handleRanking)
	sub.HandleFunc("/api/drilldown", s.handleDrilldown)
	sub.HandleFunc("/api/sessions", s.handleSessions)

	if s.staticFS != nil {
		sub.Handle("/", http.FileServer(http.FS(s.staticFS)))
	}

	if s.basePath == "" {
		return sub
	}

	root := http.NewServeMux()
	root.HandleFunc(s.basePath, func(w http.ResponseWriter, r *http.Request) {
		target := s.basePath + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	})
	root.Handle(s.basePath+"/", http.StripPrefix(s.basePath, sub))
	return root
}

func parseBool(v string) bool {
	return v == "1" || v == "true" || v == "yes"
}

func parseRange(r *http.Request) store.RangeSpec {
	q := r.URL.Query()
	startSec, _ := strconv.ParseInt(q.Get("start"), 10, 64)
	endSec, _ := strconv.ParseInt(q.Get("end"), 10, 64)
	return store.ResolveRangeParams(q.Get("range"), startSec, endSec)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"online": s.collector.Meta().Online,
	})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rs := parseRange(r)
	hideDirect := parseBool(q.Get("hide_direct"))

	split, err := s.store.QueryTrafficSplit(rs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	protos, err := s.store.QueryProtoStats(rs, hideDirect)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	trend, err := s.store.QueryTrend(rs, hideDirect)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range": rs.Key,
		"label": rs.Label,
		"now":   time.Now().Unix(),
		"step":  rs.Step,
		"table": rs.Table,
		"meta":  s.collector.Meta(),
		"split": split,
		"proto": protos,
		"trend": trend,
	})
}

func (s *Server) handleRanking(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rs := parseRange(r)
	tab := q.Get("tab")
	filter := q.Get("q")
	hideDirect := parseBool(q.Get("hide_direct"))
	groupDomain := parseBool(q.Get("group_domain"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}

	items, err := s.store.QueryRanking(rs, tab, filter, hideDirect, groupDomain, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	resp := map[string]any{
		"range": rs.Key,
		"tab":   tab,
		"items": items,
	}
	if strings.EqualFold(strings.TrimSpace(tab), "hosts") {
		total, err := s.store.CountHosts(rs, filter, hideDirect, groupDomain)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		resp["total_count"] = total
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDrilldown(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rs := parseRange(r)
	primaryTab := q.Get("primary_tab")
	primaryKey := q.Get("primary_key")
	secondaryTab := q.Get("secondary_tab")
	filter := q.Get("q")
	hideDirect := parseBool(q.Get("hide_direct"))
	groupDomain := parseBool(q.Get("group_domain"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}

	items, err := s.store.QueryDrilldown(rs, primaryTab, primaryKey, secondaryTab, filter, hideDirect, groupDomain, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range":         rs.Key,
		"primary_tab":   primaryTab,
		"primary_key":   primaryKey,
		"secondary_tab": secondaryTab,
		"items":         items,
	})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 80
	}
	hideDirect := parseBool(q.Get("hide_direct"))
	groupDomain := parseBool(q.Get("group_domain"))

	var startTS, endTS int64
	if q.Get("range") != "" {
		rs := parseRange(r)
		startTS, endTS = rs.Start, rs.End
	}
	items, err := s.store.QuerySessionsFiltered(
		q.Get("device"),
		q.Get("host"),
		q.Get("node"),
		q.Get("rule"),
		startTS,
		endTS,
		hideDirect,
		groupDomain,
		limit,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
