package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	_ "image/gif"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	"rsc.io/qr"
)

type thumbEntry struct {
	mod  int64
	data []byte
}

var (
	thumbMu    sync.Mutex
	thumbCache = map[string]thumbEntry{}
	thumbSem   = make(chan struct{}, runtime.NumCPU())
)

func handleThumb(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("p")
	if !libHas(p) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(mediaDir, filepath.FromSlash(p))
	info, err := os.Stat(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	mod := info.ModTime().UnixNano()
	thumbMu.Lock()
	e, ok := thumbCache[p]
	thumbMu.Unlock()
	if !ok || e.mod != mod {
		thumbSem <- struct{}{}
		data, err := makeThumb(full)
		<-thumbSem
		if err != nil {
			http.Redirect(w, r, "/media/"+p, http.StatusFound)
			return
		}
		e = thumbEntry{mod, data}
		thumbMu.Lock()
		if len(thumbCache) > 800 {
			thumbCache = map[string]thumbEntry{}
		}
		thumbCache[p] = e
		thumbMu.Unlock()
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=600")
	w.Write(e.data)
}

func makeThumb(full string) ([]byte, error) {
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	const W = 400
	h := W * b.Dy() / max(1, b.Dx())
	if h > 600 {
		h = 600
	}
	dst := image.NewRGBA(image.Rect(0, 0, W, max(1, h)))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 78}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func handleQRPNG(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) && !authorized(r) {
		http.Error(w, "no", 401)
		return
	}
	code, err := qr.Encode(remoteLink(), qr.M)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	code.Scale = 12
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	img, err := png.Decode(bytes.NewReader(code.PNG()))
	if err != nil {
		w.Write(code.PNG())
		return
	}
	png.Encode(w, img)
}

func printQR(text string) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return
	}
	n := code.Size
	black := func(x, y int) bool {
		if x < 0 || y < 0 || x >= n || y >= n {
			return false
		}
		return code.Black(x, y)
	}
	var sb strings.Builder
	for y := -2; y < n+2; y += 2 {
		sb.WriteString("    ")
		for x := -2; x < n+2; x++ {
			top, bot := black(x, y), black(x, y+1)
			switch {
			case !top && !bot:
				sb.WriteRune('█')
			case top && bot:
				sb.WriteRune(' ')
			case top:
				sb.WriteRune('▄')
			default:
				sb.WriteRune('▀')
			}
		}
		sb.WriteString("\n")
	}
	fmt.Print(sb.String())
}

func openShowWindow() {
	url := fmt.Sprintf("http://localhost:%d/show", port)
	profile := filepath.Join(baseDir, ".show-browser")
	chromeArgs := func() []string {
		args := []string{
			"--user-data-dir=" + profile,
			"--no-first-run",
			"--no-default-browser-check",
			"--autoplay-policy=no-user-gesture-required",
			"--disable-features=Translate,msEdgeTranslate",
			"--disable-session-crashed-bubble",
			"--hide-crash-restore-bubble",
			fmt.Sprintf("--window-position=%d,%d", settings.ShowWindowX, settings.ShowWindowY),
			"--kiosk",
		}
		return args
	}

	var candidates []string
	if settings.Browser != "" {
		candidates = append(candidates, settings.Browser)
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
		}
	} else {
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge", "brave-browser"} {
			if p := findTool(n); p != "" {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err != nil {
			continue
		}
		low := strings.ToLower(filepath.Base(c))
		if strings.Contains(low, "firefox") {
			if startFirefox(c, url) == nil {
				return
			}
			continue
		}
		args := chromeArgs()
		if strings.Contains(low, "msedge") {
			args = append(args, "--edge-kiosk-type=fullscreen")
		}
		args = append(args, url)
		if err := exec.Command(c, args...).Start(); err == nil {
			fmt.Println("  Opened the show screen in", filepath.Base(c), "(press Alt+F4 on the laptop to close it)")
			return
		}
	}
	if ff := findTool("firefox"); ff != "" {
		if startFirefox(ff, url) == nil {
			return
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if cmd.Start() != nil {
		fmt.Println("  Open this on the laptop for the show screen:", url)
	} else {
		fmt.Println("  Opened the show screen in your browser. Press F11 for fullscreen and click once to allow sound.")
	}
}

func startFirefox(bin, url string) error {
	profile := filepath.Join(baseDir, ".show-firefox")
	os.MkdirAll(profile, 0o755)
	prefs := `user_pref("media.autoplay.default", 0);
user_pref("media.autoplay.blocking_policy", 0);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.aboutwelcome.enabled", false);
user_pref("datareporting.policy.dataSubmissionPolicyBypassNotification", true);
user_pref("browser.sessionstore.resume_from_crash", false);
user_pref("toolkit.telemetry.reportingpolicy.firstRun", false);
user_pref("trailhead.firstrun.didSeeAboutWelcome", true);
`
	os.WriteFile(filepath.Join(profile, "user.js"), []byte(prefs), 0o644)
	err := exec.Command(bin, "--profile", profile, "--no-remote", "--kiosk", url).Start()
	if err == nil {
		fmt.Println("  Opened the show screen in Firefox (press Alt+F4 on the laptop to close it)")
	}
	return err
}
