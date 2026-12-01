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
	"sort"
	"strings"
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
	baseDir   string
	mediaDir  string
	settings  Settings
	remoteURL string
	allURLs   []string
	port      int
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
	mediaDir = filepath.Join(baseDir, "media")
	for _, d := range []string{"music", "videos", "images", "slides", "sounds"} {
		os.MkdirAll(filepath.Join(mediaDir, d), 0o755)
	}
	loadSettings()

	ln, p, err := listen(settings.Port)
	if err != nil {
		fmt.Println("Could not start the server:", err)
		waitExit()
		return
	}
	port = p

	ips := lanIPs()
	for _, ip := range ips {
		allURLs = append(allURLs, fmt.Sprintf("http://%s:%d", ip, port))
	}
	if len(allURLs) > 0 {
		remoteURL = allURLs[0]
	} else {
		remoteURL = fmt.Sprintf("http://localhost:%d", port)
	}

	initState()
	go scanLibrary(true)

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

func lanIPs() []string {
	type cand struct {
		ip    string
		score int
	}
	var list []cand
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(ifc.Name)
		score := 0
		for _, bad := range []string{"docker", "veth", "br-", "virbr", "vbox", "vmnet", "vethernet", "wsl", "hyper-v", "tailscale", "zt", "tun", "tap"} {
			if strings.Contains(name, bad) {
				score -= 10
			}
		}
		if strings.Contains(name, "wi-fi") || strings.Contains(name, "wlan") || strings.HasPrefix(name, "wl") {
			score += 3
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := score
			switch {
			case ip4[0] == 192 && ip4[1] == 168:
				s += 5
			case ip4[0] == 10:
				s += 4
			case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
				s += 2
			}
			list = append(list, cand{ip4.String(), s})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	var out []string
	for _, c := range list {
		out = append(out, c.ip)
	}
	return out
}

func remoteLink() string {
	return remoteURL + "/?code=" + settings.RemoteCode
}

func printBanner() {
	fmt.Println()
	fmt.Println("  TALLY is running. Keep this window open.")
	fmt.Println()
	fmt.Println("  On your phone (same Wi-Fi as this laptop), scan the code or open:")
	fmt.Println()
	fmt.Println("     " + remoteLink())
	for _, u := range allURLs[min(1, len(allURLs)):] {
		fmt.Println("     (or " + u + ")")
	}
	fmt.Println()
	fmt.Println("  Remote code: " + settings.RemoteCode)
	if len(allURLs) == 0 {
		fmt.Println()
		fmt.Println("  WARNING: this laptop is not on a network. Connect to Wi-Fi (or a phone hotspot),")
		fmt.Println("  then close this window and start Tally again.")
	}
	fmt.Println()
	printQR(remoteLink())
	fmt.Println()
	fmt.Printf("  Show screen: http://localhost:%d/show\n", port)
	fmt.Println("  Media folder: " + mediaDir)
	fmt.Println()
	fmt.Println("  If the phone can't connect: when Windows asks about the firewall, click Allow.")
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

func authorized(r *http.Request) bool {
	if isLocal(r) {
		return true
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		code = r.Header.Get("X-Remote-Code")
	}
	return code == settings.RemoteCode
}

func handleInfo(w http.ResponseWriter, r *http.Request) {
	info := map[string]any{
		"ok":     authorized(r),
		"urls":   allURLs,
		"remote": remoteURL,
		"port":   port,
		"local":  isLocal(r),
	}
	if isLocal(r) {
		info["code"] = settings.RemoteCode
	}
	writeJSON(w, info)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(v)
}
