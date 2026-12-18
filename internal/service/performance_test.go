//go:build performance

package service

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// 每轮都是新工作区，分别测首次扫描、首次映射和常驻缓存命中。
func TestPerformanceFiles(t *testing.T) {
	// 只在分配量采样时固定一个 P，避免跨 P 调度引入不同数量的 sync.Pool 首次分配。
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for i := range 6 {
		s, dir := setup(t)
		s.EnableCache()
		stamp := time.Now().Add(-time.Hour)
		for n := range 256 {
			path := filepath.Join(dir, strconv.Itoa(n)+".jsonl")
			writeText(t, path, `{"type":"user","cwd":"/sample/project","sessionId":"s"}`+"\n")
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		state(t, s)
		runtime.GC()
		measure := func(name, op string) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			data, err := s.Do(t.Context(), Request{Op: op})
			runtime.ReadMemStats(&after)
			if err != nil {
				t.Fatal(err)
			}
			if op == "projects" && len(data.(map[string]string)) != 1 {
				t.Fatal("项目映射异常")
			}
			if op == "rescan" && (len(data.(Report).Results) != 1 || data.(Report).Results[0].Duplicates != 0) {
				t.Fatal("扫描结果异常")
			}
			if i > 0 {
				t.Logf("PERF %s_bytes %d", name, after.TotalAlloc-before.TotalAlloc)
			}
		}
		measure("scan", "rescan")
		measure("projects", "projects")
		measure("warm_scan", "rescan")
		s.Close()
	}
}
