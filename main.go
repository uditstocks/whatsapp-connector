// kuku: lets ChatGPT read ONE WhatsApp group, live, from your own PC.
//
// How it works: kuku links to WhatsApp like WhatsApp Web, saves only the chosen
// group's messages in kuku-data/messages.db, and offers ChatGPT three read-only
// tools (status, search, read a time period) over a private Tailscale link.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const version = "1.0.0"

type App struct {
	dataDir    string
	cfg        *Config
	store      *Store
	status     Status
	cli        *whatsmeow.Client
	container  *sqlstore.Container
	publicHost string // e.g. my-pc.tail1234.ts.net

	mu      sync.Mutex
	pending map[types.JID][]*events.Message // group messages seen before you chose a group
}

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = strings.ToLower(strings.TrimLeft(os.Args[1], "-/"))
	}
	dataDir, err := dataDirectory()
	if err != nil {
		fail(err)
	}
	switch cmd {
	case "", "start", "run":
		err = run(dataDir)
	case "show-link":
		err = showLink(dataDir, false)
	case "new-link":
		err = showLink(dataDir, true)
	case "reset":
		err = reset(dataDir)
	case "autostart":
		on := len(os.Args) < 3 || strings.ToLower(os.Args[2]) != "off"
		var path string
		if path, err = setAutostart(on); err == nil {
			if on {
				say("✔ kuku will now start by itself when you log in to Windows. (" + path + ")")
				say("  To undo: kuku.exe autostart off")
			} else {
				say("✔ kuku will no longer start by itself.")
			}
		}
	case "help", "h", "?":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func usage() {
	say(`kuku ` + version + ` — let ChatGPT read one WhatsApp group

  kuku.exe                 start kuku (first time: link WhatsApp and choose the group)
  kuku.exe show-link       show the link to paste into ChatGPT
  kuku.exe new-link        make a new secret link (the old one stops working)
  kuku.exe reset           unlink WhatsApp and delete saved messages (to start over / change group)
  kuku.exe autostart       start kuku automatically when you log in to Windows
  kuku.exe autostart off   stop starting automatically`)
}

func dataDirectory() (string, error) {
	dir := os.Getenv("KUKU_DATA")
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(filepath.Dir(exe), "kuku-data")
	}
	return dir, os.MkdirAll(dir, 0o700)
}

func run(dataDir string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	say("kuku " + version + " — WhatsApp group → ChatGPT")
	cfg, err := LoadConfig(dataDir)
	if err != nil {
		return err
	}

	// Claim kuku's port first: this also stops two copies running at once.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", cfg.Port))
	if err != nil {
		return fmt.Errorf("kuku seems to be running already (port %d is busy). Close the other kuku window first", cfg.Port)
	}
	defer ln.Close()

	st, err := OpenStore(filepath.Join(dataDir, "messages.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	a := &App{dataDir: dataDir, cfg: cfg, store: st, pending: map[types.JID][]*events.Message{}}
	if err := a.openWhatsApp(ctx); err != nil {
		return err
	}
	defer a.cli.Disconnect()

	if !a.isLinked() {
		if err := a.link(ctx); err != nil {
			return err
		}
	} else if err := a.cli.Connect(); err != nil {
		return fmt.Errorf("could not reach WhatsApp (check your internet): %w", err)
	}
	if a.groupJID() == "" {
		if err := a.chooseGroup(ctx); err != nil {
			return err
		}
	}

	// Give ChatGPT a way in.
	link := ""
	base, tsErr := setupPublicURL(cfg.Port)
	if tsErr == nil {
		a.publicHost = strings.TrimPrefix(base, "https://")
		link = base + "/" + cfg.Secret + "/mcp"
		_ = os.WriteFile(filepath.Join(dataDir, "chatgpt-link.txt"), []byte(link+"\r\n"), 0o600)
	}

	srv := &http.Server{Handler: a.httpHandler(), ReadHeaderTimeout: 15 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logf("!! The ChatGPT connection stopped: %v", err)
		}
	}()
	keepAwake()

	line := strings.Repeat("─", 70)
	say("")
	say(line)
	say(" ✔ kuku is running. Keep this window open (you can minimise it).")
	say("   Group:     " + cfg.GroupName)
	say("   WhatsApp:  " + a.status.Text())
	if tsErr == nil {
		say("   ChatGPT link (keep it private):")
		say("   " + link)
		if copyToClipboard(link) {
			say("   (already copied — just paste it into ChatGPT)")
		}
	} else if errors.Is(tsErr, errNoTailscale) {
		say("   ChatGPT link: not ready — Tailscale is not installed.")
		say("   Install it from https://tailscale.com/download , log in, then restart kuku.")
		say("   (Messages are still being saved in the meantime.)")
	} else {
		say("   ChatGPT link: not ready — " + tsErr.Error())
		say("   Fix that, then restart kuku. (Messages are still being saved in the meantime.)")
	}
	say("   Your PC will not go to sleep while kuku is running.")
	say(line)
	say("")

	<-ctx.Done()
	say("Stopping kuku…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return nil
}

func showLink(dataDir string, rotate bool) error {
	cfg, err := LoadConfig(dataDir)
	if err != nil {
		return err
	}
	if rotate {
		cfg.Secret = newSecret()
		if err := cfg.Save(); err != nil {
			return err
		}
		say("✔ Made a new secret link. The old link no longer works.")
		say("  Restart kuku, then in ChatGPT replace the connector's URL with the new link.")
	}
	ts := findTailscale()
	if ts == "" {
		return errNoTailscale
	}
	host, err := tailscaleHost(ts)
	if err != nil {
		return err
	}
	link := "https://" + host + "/" + cfg.Secret + "/mcp"
	say("Your ChatGPT link (keep it private):")
	say(link)
	if copyToClipboard(link) {
		say("(copied to the clipboard)")
	}
	return nil
}

func reset(dataDir string) error {
	say("This will unlink kuku from your WhatsApp and delete all messages kuku saved.")
	say("Your ChatGPT link stays the same.")
	fmt.Print("Type YES and press Enter to continue: ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(strings.ToUpper(answer)) != "YES" {
		say("Cancelled — nothing was changed.")
		return nil
	}
	ctx := context.Background()
	cfg, err := LoadConfig(dataDir)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", cfg.Port))
	if err != nil {
		return errors.New("kuku is still running — close the kuku window first, then run reset again")
	}
	ln.Close()
	a := &App{dataDir: dataDir, cfg: cfg, pending: map[types.JID][]*events.Message{}}
	if err := a.openWhatsApp(ctx); err == nil {
		if a.isLinked() && a.cli.Connect() == nil && a.cli.WaitForConnection(20*time.Second) {
			if err := a.cli.Logout(ctx); err == nil {
				say("✔ Unlinked from WhatsApp.")
			}
		}
		a.cli.Disconnect()
		_ = a.container.Close()
	}
	for _, name := range []string{"session.db", "messages.db"} {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			p := filepath.Join(dataDir, name+suffix)
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("could not delete %s (is kuku still running? close it first): %w", p, err)
			}
		}
	}
	cfg.GroupJID, cfg.GroupName = "", ""
	if err := cfg.Save(); err != nil {
		return err
	}
	say("✔ Done. If \"kuku\" still shows under Linked devices on your phone, remove it there.")
	say("  Start kuku again to link WhatsApp and choose a group.")
	return nil
}

// ---------- small helpers ----------

func say(s string) { fmt.Println(s) }

func logf(format string, args ...any) {
	fmt.Printf("%s  %s\n", time.Now().Format("15:04"), fmt.Sprintf(format, args...))
}

func (a *App) logTool(what string) { logf("ChatGPT %s", what) }

func fail(err error) {
	fmt.Println()
	fmt.Println("Problem: " + err.Error())
	if runtime.GOOS == "windows" {
		fmt.Print("\nPress Enter to close this window.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(1)
}

func copyToClipboard(s string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	cmd := exec.Command("cmd", "/c", "clip")
	cmd.Stdin = strings.NewReader(s)
	return cmd.Run() == nil
}
