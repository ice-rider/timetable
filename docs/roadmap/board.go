package main

import (
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

//go:embed board.html
var html embed.FS

var (
	reHead = regexp.MustCompile(`(?m)^([^:\n]+): (.+)$`)
	reDeps = regexp.MustCompile(`TT-\d{3}`)
)

type Task struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Stage  string   `json:"stage"`
	Status string   `json:"status"`
	Owner  string   `json:"owner"`
	Deps   []string `json:"deps"`
}

func field(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return ""
}

func tasks(dir string) ([]Task, error) {
	files, err := filepath.Glob(filepath.Join(dir, "TT-[0-9][0-9][0-9].md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	out := make([]Task, 0, len(files))
	for _, p := range files {
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		head := strings.SplitN(string(b), "##", 2)[0]
		m := make(map[string]string)
		for _, s := range reHead.FindAllStringSubmatch(head, -1) {
			m[strings.TrimSpace(s[1])] = strings.TrimSpace(s[2])
		}
		first := strings.SplitN(head, "\n", 2)[0]
		title := strings.TrimPrefix(first, "# "+filepath.Base(p)+" — ")
		deps := reDeps.FindAllString(field(m, "Зависимости"), -1)
		uniq := make(map[string]struct{})
		for _, d := range deps {
			uniq[d] = struct{}{}
		}
		keys := make([]string, 0, len(uniq))
		for k := range uniq {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out = append(out, Task{
			ID:     strings.TrimSuffix(filepath.Base(p), ".md"),
			Title:  title,
			Stage:  field(m, "Этап"),
			Status: field(m, "Статус"),
			Owner:  field(m, "Исполнитель"),
			Deps:   keys,
		})
	}
	return out, nil
}

type hub struct {
	mu      sync.Mutex
	clients map[*websocket.Conn]struct{}
	last    string
}

func (h *hub) add(c *websocket.Conn) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *hub) drop(c *websocket.Conn) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func (h *hub) broadcast(msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if _, err := c.Write(msg); err != nil {
			c.Close()
			delete(h.clients, c)
		}
	}
}

func (h *hub) watch(dir string) {
	for {
		rows, err := tasks(dir)
		if err == nil {
			if b, err := json.Marshal(rows); err == nil {
				s := string(b)
				if s != h.last {
					h.last = s
					h.broadcast(b)
				}
			}
		}
		time.Sleep(2 * time.Second)
	}
}

func main() {
	root, _ := os.Getwd()
	dir := filepath.Join(root, "tasks")

	h := &hub{clients: make(map[*websocket.Conn]struct{})}
	go h.watch(dir)

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		b, _ := html.ReadFile("board.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})

	http.Handle("/ws", websocket.Handler(func(c *websocket.Conn) {
		h.add(c)
		defer h.drop(c)
		if h.last != "" {
			c.Write([]byte(h.last))
		}
		buf := make([]byte, 64)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}))

	log.Println("http://127.0.0.1:8765")
	log.Fatal(http.ListenAndServe("127.0.0.1:8765", nil))
}