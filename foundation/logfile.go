package foundation

import (
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// dailyFile writes the log to storage/logs/arves-YYYY-MM-DD.log, starts a new
// file each day and deletes files older than keep days. LOG_CHANNEL=daily.
type dailyFile struct {
	dir  string
	keep int
	mu   sync.Mutex
	day  string
	f    *os.File
}

func (d *dailyFile) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := time.Now().Format("2006-01-02")
	if d.f == nil || day != d.day {
		if d.f != nil {
			d.f.Close()
		}
		if err := os.MkdirAll(d.dir, 0o750); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(filepath.Join(d.dir, "arves-"+day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return 0, err
		}
		d.f, d.day = f, day
		d.prune()
	}
	return d.f.Write(p)
}

func (d *dailyFile) prune() {
	files, _ := filepath.Glob(filepath.Join(d.dir, "arves-*.log"))
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	for i := d.keep; i < len(files); i++ {
		os.Remove(files[i])
	}
}

// LatestLog returns the newest daily log file, or "" when there is none.
func LatestLog(dir string) string {
	files, _ := filepath.Glob(filepath.Join(dir, "arves-*.log"))
	if len(files) == 0 {
		return ""
	}
	sort.Strings(files)
	return files[len(files)-1]
}
