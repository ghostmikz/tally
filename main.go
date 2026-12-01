package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type Settings struct {
	Port           int    `json:"port"`
	RemoteCode     string `json:"remote_code"`
	OpenShowWindow bool   `json:"open_show_window"`
	ShowWindowX    int    `json:"show_window_x"`
	ShowWindowY    int    `json:"show_window_y"`
	Browser        string `json:"browser"`
}

var (
	baseDir  string
	mediaDir string
	settings Settings
	port     int
)

func main() {
	exe, err := os.Executable()
	if err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
		baseDir = filepath.Dir(exe)
	}
	if baseDir == "" || strings.Contains(baseDir, "go-build") {
		baseDir, _ = os.Getwd()
	}
	setupConsole()
	mediaDir = filepath.Join(baseDir, "media")
	for _, d := range []string{"music", "videos", "images", "slides", "sounds"} {
		os.MkdirAll(filepath.Join(mediaDir, d), 0o755)
	}
	loadSettings()

	if warnTempFolder() {
		waitExit()
		return
	}
	if running, shows := alreadyRunning(settings.Port); running {
		fmt.Println()
		fmt.Println("  Tally is already running on this laptop. Use the black window that's already open.")
		if shows == 0 && settings.OpenShowWindow {
			fmt.Println("  Its show screen was closed, so it's opening again.")
			port = settings.Port
			openShowWindow()
		}
		fmt.Println()
		fmt.Println("  This window closes by itself.")
		time.Sleep(6 * time.Second)
		return
	}

	ln, p, err := listen(settings.Port)
	if err != nil {
		fmt.Println("Could not start the server:", err)
		waitExit()
		return
	}
	port = p

	addrs = scanAddrs()
	go watchAddrs()

	initState()
	go func() {
		scanLibrary(true)
		watchMedia()
	}()

	mux := http.NewServeMux()
	web, _ := fs.Sub(webFS, "web")
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			serveWebFile(w, r, web, "remote.html")
			return
		}
		if r.URL.Path == "/show" {
			serveWebFile(w, r, web, "show.html")
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.FileServer(http.FS(web)).ServeHTTP(w, r)
	})
	mux.Handle("/media/", http.StripPrefix("/media/", mediaHandler()))
	mux.HandleFunc("/thumb", handleThumb)
	mux.HandleFunc("/qr.png", handleQRPNG)
	mux.HandleFunc("/api/info", handleInfo)
	mux.HandleFunc("/api/library", handleLibrary)
	mux.HandleFunc("/api/events", handleEvents)
	mux.HandleFunc("/api/cmd", handleCmd)
	mux.HandleFunc("/api/report", handleReport)

	printBanner()

	if settings.OpenShowWindow {
		go func() {
			time.Sleep(600 * time.Millisecond)
			openShowWindow()
		}()
	}

	srv := &http.Server{Handler: mux}
	if err := srv.Serve(ln); err != nil {
		fmt.Println("Server stopped:", err)
		waitExit()
	}
}

func serveWebFile(w http.ResponseWriter, r *http.Request, web fs.FS, name string) {
	b, err := fs.ReadFile(web, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

func mediaHandler() http.Handler {
	fsrv := http.FileServer(http.Dir(mediaDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		fsrv.ServeHTTP(w, r)
	})
}

func loadSettings() {
	settings = Settings{Port: 8080, OpenShowWindow: true}
	path := filepath.Join(baseDir, "settings.json")
	b, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(b, &settings); err != nil {
			fmt.Println("settings.json has a mistake, using defaults:", err)
		}
	}
	changed := err != nil
	if settings.Port == 0 {
		settings.Port = 8080
	}
	if settings.RemoteCode == "" {
		r := rand.New(rand.NewSource(time.Now().UnixNano()))
		settings.RemoteCode = fmt.Sprintf("%04d", r.Intn(10000))
		changed = true
	}
	if changed {
		out, _ := json.MarshalIndent(settings, "", "  ")
		os.WriteFile(path, out, 0o644)
	}
}

func alreadyRunning(p int) (bool, int) {
	c := http.Client{Timeout: 800 * time.Millisecond}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/info", p))
	if err != nil {
		return false, 0
	}
	defer resp.Body.Close()
	var info struct {
		Addrs *[]Addr `json:"addrs"`
		Shows int     `json:"shows"`
	}
	if json.NewDecoder(resp.Body).Decode(&info) != nil || info.Addrs == nil {
		return false, 0
	}
	return true, info.Shows
}

func warnTempFolder() bool {
	low := strings.ToLower(baseDir)
	tmp := strings.ToLower(os.TempDir())
	if tmp == "" || !strings.HasPrefix(low, tmp) {
		return false
	}
	if !strings.Contains(low, ".zip") && !strings.Contains(low, "rar$") && !strings.Contains(low, "7z") && !strings.Contains(low, "temp1_") {
		return false
	}
	fmt.Println()
	fmt.Println("  Tally is running from inside the zip file, so it can't find your media folder.")
	fmt.Println("  Close this window, right-click the zip, pick Extract All, and start Tally")
	fmt.Println("  from the extracted folder.")
	fmt.Println()
	return true
}

func listen(start int) (net.Listener, int, error) {
	var lastErr error
	for p := start; p < start+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err == nil {
			return ln, p, nil
		}
		lastErr = err
	}
	return nil, 0, lastErr
}

func printBanner() {
	fmt.Println()
	fmt.Println("  TALLY is running. Keep this window open.")
	fmt.Println()
	fmt.Println("  On your phone, scan the code or open the link.")
	fmt.Println("  Your phone must be on the same network as this laptop.")
	printAddrs()
	fmt.Println("  Remote code: " + settings.RemoteCode)
	fmt.Println()
	fmt.Printf("  Show screen: http://localhost:%d/show\n", port)
	fmt.Println("  Media folder: " + mediaDir)
	fmt.Println()
	fmt.Println("  If the phone can't connect: when Windows asks about the firewall, tick both")
	fmt.Println("  Private and Public networks, then click Allow.")
	fmt.Println()
}

func waitExit() {
	fmt.Println("Press Enter to close.")
	fmt.Scanln()
}

func isLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

var (
	failMu sync.Mutex
	fails  = map[string][]time.Time{}
)

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func authorized(r *http.Request) bool {
	if isLocal(r) {
		return true
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		code = r.Header.Get("X-Remote-Code")
	}
	ip := clientIP(r)
	failMu.Lock()
	defer failMu.Unlock()
	recent := fails[ip][:0]
	for _, t := range fails[ip] {
		if time.Since(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	fails[ip] = recent
	if len(recent) >= 10 {
		return false
	}
	if code == settings.RemoteCode {
		return true
	}
	if code != "" {
		fails[ip] = append(fails[ip], time.Now())
	}
	return false
}

func handleInfo(w http.ResponseWriter, r *http.Request) {
	ok := authorized(r)
	failMu.Lock()
	locked := !ok && len(fails[clientIP(r)]) >= 10
	failMu.Unlock()
	info := map[string]any{
		"locked": locked,
		"ok":     ok,
		"addrs":  currentAddrs(),
		"remote": remoteURL(),
		"port":   port,
		"local":  isLocal(r),
	}
	if isLocal(r) {
		info["code"] = settings.RemoteCode
		mu.Lock()
		info["shows"] = st.Shows
		mu.Unlock()
	}
	writeJSON(w, info)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(v)
}
