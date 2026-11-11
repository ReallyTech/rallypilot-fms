package api

import (
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
)

// databaseFiles are the SQLite files that make up the event database.
var databaseFiles = []string{"rallypilot.db", "rallypilot.db-wal", "rallypilot.db-shm"}

func (s *Server) routeSystem(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system", s.requireRole(s.handleSystem, auth.RoleFTA))
}

// systemInfo is the read-only 系統 tab: what is running, where its data lives,
// and whether this host is ready for the field.
type systemInfo struct {
	Version       string `json:"version"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	DataDir       string `json:"dataDir,omitempty"`
	DatabaseBytes int64  `json:"databaseBytes"`
	// LastBackup is the newest backup of any kind, by its file time.
	LastBackup      *backupFile `json:"lastBackup,omitempty"`
	FreeDiskBytes   uint64      `json:"freeDiskBytes,omitempty"`
	Addresses       []string    `json:"addresses"`
	FieldAddress    string      `json:"fieldAddress,omitempty"`
	HasFieldAddress bool        `json:"hasFieldAddress"`
	Displays        int         `json:"displays"`
	ScoringPanels   int         `json:"scoringPanels"`
	FieldStreams    int64       `json:"fieldStreams"`
}

type backupFile struct {
	Name       string `json:"name"`
	ModifiedAt int64  `json:"modifiedAt"`
}

func (s *Server) handleSystem(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	all := hostAddresses()
	info := systemInfo{
		Version:         s.Version,
		UptimeSeconds:   int64(time.Since(s.startedAt).Seconds()),
		DataDir:         s.DataDir,
		Addresses:       []string{},
		FieldAddress:    s.FieldAddress,
		HasFieldAddress: s.FieldAddress != "" && slices.Contains(all, s.FieldAddress),
		Displays:        displaySessions(s.displayHub.ByDevice()),
		FieldStreams:    s.fieldStreams.Load(),
	}
	// Loopback and self-assigned addresses are no use to field devices.
	for _, address := range all {
		ip := net.ParseIP(address)
		if !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			info.Addresses = append(info.Addresses, address)
		}
	}
	if s.DataDir != "" {
		for _, name := range databaseFiles {
			if stat, err := os.Stat(filepath.Join(s.DataDir, name)); err == nil {
				info.DatabaseBytes += stat.Size()
			}
		}
		if free, err := freeDiskBytes(s.DataDir); err == nil {
			info.FreeDiskBytes = free
		} else {
			s.Log.Warn("read free disk space", "error", err)
		}
	}
	if s.BackupDir != "" {
		info.LastBackup = newestFile(s.BackupDir)
	}
	if s.Flow != nil {
		panels := s.Flow.State().Live.Panels
		info.ScoringPanels = panels.Red.Connected + panels.Blue.Connected
	}
	writeJSON(w, http.StatusOK, info)
}

// hostAddresses lists every IPv4 address of this host.
func hostAddresses() []string {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return []string{}
	}
	listed := []string{}
	for _, address := range addresses {
		network, ok := address.(*net.IPNet)
		if !ok || network.IP.To4() == nil {
			continue
		}
		listed = append(listed, network.IP.String())
	}
	slices.Sort(listed)
	return listed
}

// newestFile finds the most recently written file under dir, skipping
// unfinished backups.
func newestFile(dir string) *backupFile {
	var newest *backupFile
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".db" {
			return nil
		}
		stat, err := entry.Info()
		if err != nil {
			return nil
		}
		if newest == nil || stat.ModTime().Unix() > newest.ModifiedAt {
			relative, _ := filepath.Rel(dir, path)
			newest = &backupFile{Name: relative, ModifiedAt: stat.ModTime().Unix()}
		}
		return nil
	})
	return newest
}
