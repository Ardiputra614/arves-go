package foundation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDailyFile(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"2020-01-01", "2020-01-02", "2020-01-03"} {
		os.WriteFile(filepath.Join(dir, "arves-"+d+".log"), []byte("old\n"), 0o600)
	}
	w := &dailyFile{dir: dir, keep: 2}
	if _, err := w.Write([]byte("halo\n")); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "arves-*.log"))
	if len(files) != 2 {
		t.Fatalf("want 2 files kept, got %v", files)
	}
	b, _ := os.ReadFile(LatestLog(dir))
	if !strings.Contains(string(b), "halo") {
		t.Fatalf("latest log: %q", b)
	}
}
