package engram

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Server is the Engram HTTP API a session's hooks talk to.
type Server struct {
	URL    string
	Socket string
	// External is set for an address from ENGRAM_URL or ENGRAM_SOCKET, which the Engram plugin never
	// starts or stops, so Bushi never offers to restart it either.
	External bool
}

// ServerFromEnv picks the server the way Engram's own hooks do: ENGRAM_URL, else ENGRAM_SOCKET, else
// 127.0.0.1 on ENGRAM_PORT (7437 when unset or invalid), so a trial run's private server is the one read.
func ServerFromEnv(getenv func(string) string) Server {
	if u := strings.TrimSpace(getenv("ENGRAM_URL")); u != "" {
		return Server{URL: u, External: true}
	}
	if s := strings.TrimSpace(getenv("ENGRAM_SOCKET")); s != "" {
		return Server{URL: "http://localhost", Socket: s, External: true}
	}
	port := 7437
	if p, err := strconv.Atoi(strings.TrimSpace(getenv("ENGRAM_PORT"))); err == nil && p > 0 && p < 65536 {
		port = p
	}
	return Server{URL: fmt.Sprintf("http://127.0.0.1:%d", port)}
}

var errStarting = errors.New("server is starting")

// fetchLimit bounds the rows read from GET /observations, which returns every type with full content
// and cannot filter by type, so it must cover a whole project for old decisions to be seen.
const fetchLimit = 20000

// responseBudget bounds both index requests once the server answers; a healthy one takes about 30 ms.
var responseBudget = time.Second

type indexEntry struct {
	ID      int    `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Created string `json:"created_at"`
}

// Index lists the decision and architecture titles of the project Engram resolves for cwd, newest
// first, in at most max bytes, ending with an overflow line when titles do not fit. It retries for up
// to wait while the server refuses connections or answers 503: Engram's own SessionStart hook may still
// be starting it, and Engram 3.8 binds its port before its store opens.
// Once the server accepts, both requests share responseBudget, so a hung server costs that, not wait.
func (s Server) Index(ctx context.Context, cwd string, max int, wait time.Duration) (string, error) {
	client := s.client()
	var current struct {
		Project string `json:"project"`
	}
	deadline := time.Now().Add(wait)
	for {
		reqCtx, cancel := context.WithTimeout(ctx, responseBudget)
		err := s.get(reqCtx, client, "/project/current?cwd="+url.QueryEscape(cwd), &current)
		if err == nil {
			defer cancel()
			ctx = reqCtx
			break
		}
		cancel()
		var op *net.OpError
		if !errors.As(err, &op) && !errors.Is(err, errStarting) || !time.Now().Before(deadline) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	if strings.TrimSpace(current.Project) == "" {
		return "", errors.New("engram resolved no project for " + cwd)
	}
	var all []indexEntry
	if err := s.get(ctx, client, "/observations?project="+url.QueryEscape(current.Project)+"&limit="+strconv.Itoa(fetchLimit), &all); err != nil {
		return "", err
	}
	entries := slices.DeleteFunc(all, func(e indexEntry) bool { return e.Type != "decision" && e.Type != "architecture" })
	if len(entries) == 0 {
		return "", nil
	}
	slices.SortStableFunc(entries, func(a, b indexEntry) int {
		return cmp.Or(strings.Compare(b.Created, a.Created), b.ID-a.ID)
	})
	more := func(n int) string { return fmt.Sprintf("%d more, use mem_search\n", n) }
	if len(all) >= fetchLimit {
		// A full response may hide older rows, so the remainder is only a floor.
		more = func(n int) string { return fmt.Sprintf("at least %d more, use mem_search\n", n) }
	}
	out := fmt.Sprintf("Engram index for project %s, decisions and architecture, newest first:\n", current.Project)
	shown := 0
	for _, e := range entries {
		next := out + fmt.Sprintf("#%d %s\n", e.ID, strings.Join(strings.Fields(e.Title), " "))
		// Keep room for the overflow line while titles remain after this one.
		if left := len(entries) - shown - 1; len(next) > max || left > 0 && len(next)+len(more(left)) > max {
			break
		}
		out, shown = next, shown+1
	}
	if shown == 0 {
		return "", nil
	}
	if shown < len(entries) {
		out += more(len(entries) - shown)
	}
	return out, nil
}

func (s Server) client() *http.Client {
	client := &http.Client{}
	if s.Socket != "" {
		client.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", s.Socket)
		}}
	}
	return client
}

func (s Server) get(ctx context.Context, client *http.Client, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(s.URL, "/")+path, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusServiceUnavailable {
		return fmt.Errorf("engram %s: %w", path, errStarting)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("engram %s: %s", path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}
