package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

type storageCategory struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}

type storageScan struct {
	State       string            `json:"state"`
	StartedAt   *time.Time        `json:"started_at"`
	UpdatedAt   *time.Time        `json:"updated_at"`
	FinishedAt  *time.Time        `json:"finished_at"`
	NextScanAt  *time.Time        `json:"next_scan_at"`
	Directories int               `json:"directories"`
	Pending     int               `json:"pending"`
	Failed      int               `json:"failed"`
	Skipped     int               `json:"skipped"`
	Bytes       int64             `json:"bytes"`
	Categories  []storageCategory `json:"categories"`
	Issue       string            `json:"issue"`
}

type storageScanner struct {
	mu            sync.Mutex
	report        storageScan
	endpoint, key string
	client        *http.Client
	configErr     error
	interval      time.Duration
	maxDuration   time.Duration
}

func newStorageScanner() *storageScanner {
	key := strings.TrimSpace(os.Getenv("PTERODACTYL_CLIENT_API_KEY"))
	endpoint, err := pterodactylServerEndpoint(strings.TrimSpace(os.Getenv("PTERODACTYL_PANEL_URL")), strings.TrimSpace(os.Getenv("PTERODACTYL_MINECRAFT_SERVER_ID")), key)
	return &storageScanner{
		report:   storageScan{State: "idle", Categories: []storageCategory{}},
		endpoint: endpoint, key: key, configErr: err,
		client:   &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
		interval: time.Second, maxDuration: 20 * time.Minute,
	}
}

func (s *storageScanner) snapshot() storageScan {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.report
	result.Categories = append([]storageCategory{}, s.report.Categories...)
	return result
}

func (s *storageScanner) start() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if s.configErr != nil || s.report.State == "running" || (s.report.NextScanAt != nil && now.Before(*s.report.NextScanAt)) {
		return false
	}
	s.report = storageScan{State: "running", StartedAt: &now, UpdatedAt: &now, Pending: 1, Categories: []storageCategory{}}
	go s.run()
	return true
}

type panelFile struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	File    *bool  `json:"is_file"`
	Symlink *bool  `json:"is_symlink"`
}

var errStorageRateLimited = errors.New("storage rate limited")
var errStorageAccess = errors.New("storage access denied")

func (s *storageScanner) list(ctx context.Context, directory string) ([]panelFile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint+"/files/list?"+url.Values{"directory": {directory}}.Encode(), nil)
	if err != nil {
		return nil, errors.New("invalid storage request")
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Accept", "application/vnd.pterodactyl.v1+json")
	response, err := s.client.Do(req)
	if err != nil {
		return nil, errors.New("directory unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode == 429 {
		return nil, errStorageRateLimited
	}
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return nil, errStorageAccess
	}
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("directory returned HTTP %d", response.StatusCode)
	}
	// Directory listings contain metadata only. Never read file contents or follow links.
	const maxSize = 32 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxSize+1))
	if err != nil || len(data) > maxSize {
		return nil, errors.New("directory listing too large or incomplete")
	}
	var payload struct {
		Object string `json:"object"`
		Data   []struct {
			Attributes panelFile `json:"attributes"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.Object != "list" || payload.Data == nil {
		return nil, errors.New("invalid directory listing")
	}
	entries := make([]panelFile, 0, len(payload.Data))
	seen := make(map[string]bool)
	for _, item := range payload.Data {
		f := item.Attributes
		if f.Name == "" || f.Name == "." || f.Name == ".." || strings.ContainsAny(f.Name, "/\\\x00\r\n") || f.Size < 0 || f.Size > 9007199254740991 || f.File == nil || f.Symlink == nil || seen[f.Name] {
			return nil, errors.New("invalid directory entry")
		}
		seen[f.Name] = true
		entries = append(entries, f)
	}
	return entries, nil
}

func storageGroup(file string) string {
	under := func(prefix string) bool { return strings.HasPrefix(file, prefix+"/") }
	switch {
	case under("/world/dimensions/minecraft/overworld"), under("/world/region"), under("/world/entities"), under("/world/poi"):
		return "Overworld"
	case under("/world/dimensions/minecraft/the_nether"), under("/world/DIM-1"), under("/world_nether"):
		return "Nether"
	case under("/world/dimensions/minecraft/the_end"), under("/world/DIM1"), under("/world_the_end"):
		return "End"
	case under("/world"):
		return "Other world data"
	case under("/plugins/Pl3xMap/web/tiles"):
		return "Rendered map tiles"
	case under("/plugins"):
		return "Plugins and databases"
	case under("/logs"):
		return "Logs"
	case under("/backups"):
		return "Local backups"
	case under("/libraries"), under("/versions"), under("/cache"), under("/.cache"), under("/.paper"), file == "/server.jar":
		return "Server software and caches"
	default:
		return "Other files"
	}
}

func (s *storageScanner) run() {
	ctx, cancel := context.WithTimeout(context.Background(), s.maxDuration)
	defer cancel()
	report := s.snapshot()
	queue := []string{"/"}
	groups := make(map[string]storageCategory)
	publish := func() {
		now := time.Now().UTC()
		report.UpdatedAt = &now
		report.Pending = len(queue)
		report.Categories = make([]storageCategory, 0, len(groups))
		for _, group := range groups {
			report.Categories = append(report.Categories, group)
		}
		sort.Slice(report.Categories, func(i, j int) bool {
			if report.Categories[i].Bytes == report.Categories[j].Bytes {
				return report.Categories[i].Name < report.Categories[j].Name
			}
			return report.Categories[i].Bytes > report.Categories[j].Bytes
		})
		s.mu.Lock()
		s.report = report
		s.mu.Unlock()
	}
	for len(queue) > 0 && report.Directories < 2000 && ctx.Err() == nil {
		last := len(queue) - 1
		directory := queue[last]
		queue = queue[:last]
		entries, err := s.list(ctx, directory)
		if err != nil {
			report.Failed++
			report.Issue = "Some directories could not be measured."
			if errors.Is(err, errStorageRateLimited) || errors.Is(err, errStorageAccess) {
				if errors.Is(err, errStorageRateLimited) {
					report.Issue = "The Panel rate limit stopped this scan. Try again later."
				} else {
					report.Issue = "The Panel denied file-list access. Check its API permissions."
				}
				publish()
				break
			}
		} else {
			report.Directories++
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
			for _, entry := range entries {
				if *entry.Symlink {
					report.Skipped++
					continue
				}
				file := path.Join(directory, entry.Name)
				if !*entry.File {
					queue = append(queue, file)
					continue
				}
				if report.Bytes > 9007199254740991-entry.Size {
					report.Failed++
					report.Issue = "File totals exceeded the supported size."
					continue
				}
				name := storageGroup(file)
				group := groups[name]
				group.Name = name
				group.Bytes += entry.Size
				group.Files++
				groups[name] = group
				report.Bytes += entry.Size
			}
		}
		publish()
		select {
		case <-ctx.Done():
		case <-time.After(s.interval):
		}
	}
	if len(queue) > 0 && report.Issue == "" {
		report.Issue = "The scan reached its time or directory limit."
	}
	report.State = "complete"
	if len(queue) > 0 || report.Failed > 0 || report.Skipped > 0 {
		report.State = "partial"
	}
	now := time.Now().UTC()
	next := now.Add(5 * time.Minute)
	report.FinishedAt, report.NextScanAt = &now, &next
	publish()
}
