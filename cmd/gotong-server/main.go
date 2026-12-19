// gotong-server runs the Gotong core without a window, so agents, routines
// and the webhook keep working on an always-on machine (a VPS, a mini PC or
// a desktop). The desktop app (Remote mode) and later a phone connect to it.
//
//	gotong-server set-key                      # once: paste the OpenRouter key
//	gotong-server token add macbook            # once per device; prints its token
//	gotong-server                              # serve on 127.0.0.1:8787
//	gotong-server -addr 100.101.102.103:8787   # serve on the Tailscale address
//
// Data lives in GOTONG_HOME (default: the OS config folder + /gotong).
// Routines use the machine's time zone; set TZ=Asia/Jakarta on a UTC server.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
	"github.com/aslamabdurrohim/gotong/core/webui"
)

// Version is set at build time with -ldflags "-X main.Version=...".
var Version = "dev"

// DefaultAddr only accepts connections from this machine.
const DefaultAddr = "127.0.0.1:8787"

const usage = `gotong-server: the Gotong core as an always-on server

Usage:
  gotong-server [-addr host:port]       serve (default ` + DefaultAddr + `)
  gotong-server setup [-print]          open the setup page (keys, pairing, devices) on this computer
  gotong-server pair [device]           make a one-time pairing code for a new device (10 minutes)
  gotong-server set-key                 save the OpenRouter key (read from stdin)
  gotong-server set-local-models <url>  use local models (Ollama, LM Studio) at this address;
                                        works without an OpenRouter key
  gotong-server set-tavily-key          save the Tavily key for web search (read from stdin;
                                        an empty line removes it)
  gotong-server token add <device>      add a device and print its token (shown once)
  gotong-server token list              list devices
  gotong-server token revoke <device>   remove a device; its token stops working
  gotong-server import <folder> [-force]  copy chats, agents and mcp.json from a desktop
                                        Gotong data folder (quit the app first)
  gotong-server backup [-dir d] [-keep n]  copy the database now (also done daily while serving)
  gotong-server export [-o file]         one backup file to move this server to another machine
                                        (chats, agents, skills, knowledge, routines, MCP servers,
                                        settings; not the keys or paired devices)
  gotong-server restore [-force] <file>  load such a file into this server (stop it first)
  gotong-server info                    show the data folder, time zone and devices
  gotong-server doctor [-fix] [-undo]   check the data folder, settings, database, disk and
                                        backups; -fix asks before each repair and backs up
                                        first; -undo puts back the last repair
  gotong-server gotools <folder>        MCP server (stdio) with go build/test/vet, go mod tidy
                                        and gofmt for one project folder; add it in Tools
  gotong-server version

Every command also takes -data <folder> (same as GOTONG_HOME).
Environment: GOTONG_HOME (data folder), TZ (time zone for routines),
GOTONG_MODEL (default model), OPENROUTER_API_KEY (overrides set-key),
TAVILY_API_KEY (overrides set-tavily-key).
`

func main() {
	log.SetFlags(log.LstdFlags)
	os.Args = takeDataFlag(os.Args)
	dir, err := config.Dir()
	if err != nil {
		fatal(err)
	}
	// The server keeps secrets in a file, never in the OS keychain.
	app.Keychain = &secrets.File{Path: filepath.Join(dir, "secrets.json")}
	tokens := &api.Tokens{Path: filepath.Join(dir, "devices.json")}

	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "", "serve":
		serve(dir, tokens, args)
	case "set-key":
		setKey()
	case "set-tavily-key":
		setTavilyKey()
	case "set-local-models":
		setLocalModels(dir, args)
	case "setup":
		setupCmd(dir, args)
	case "pair":
		pairCmd(dir, args)
	case "token":
		token(tokens, args)
	case "import":
		importData(dir, args)
	case "backup":
		backupCmd(dir, args)
	case "export":
		exportCmd(dir, args)
	case "restore":
		restoreCmd(dir, args)
	case "info":
		info(dir, tokens)
	case "doctor":
		doctorCmd(dir, args)
	case "gotools":
		goToolsCmd(args)
	case "version":
		fmt.Println(Version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

// takeDataFlag handles "-data <folder>" anywhere on the command line by
// setting GOTONG_HOME, and removes it from the arguments.
func takeDataFlag(argv []string) []string {
	out := argv[:1]
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case (a == "-data" || a == "--data") && i+1 < len(argv):
			os.Setenv("GOTONG_HOME", argv[i+1])
			i++
		case strings.HasPrefix(a, "-data=") || strings.HasPrefix(a, "--data="):
			os.Setenv("GOTONG_HOME", a[strings.Index(a, "=")+1:])
		default:
			out = append(out, a)
		}
	}
	return out
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func serve(dir string, tokens *api.Tokens, args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", DefaultAddr, "address to listen on (use your Tailscale IP to reach it from other devices)")
	adminAddr := fs.String("admin-addr", "", "setup page address, this computer only (default: 127.0.0.1 and the -addr port + 1)")
	backupDir := fs.String("backup-dir", "", "folder for the daily database backup (default: <data folder>/backups)")
	keep := fs.Int("backup-keep", 14, "daily backups to keep; 0 turns daily backups off")
	fs.Parse(args)
	if *adminAddr == "" {
		*adminAddr = defaultAdminAddr(*addr)
	}

	devices, err := tokens.List()
	if err != nil {
		fatal(err)
	}
	if err := checkLoopback(*adminAddr); err != nil {
		fatal(err)
	}
	warnAddr(*addr)
	adminTok, err := adminToken(dir)
	if err != nil {
		fatal(err)
	}

	h := &hub.Hub{}
	b := &backend.Backend{Version: Version, Backups: newServerBackups(dir, *backupDir, *keep)}
	b.Start(context.Background(), h)
	st := b.Status()
	if !st.Ready && !st.NeedsKey {
		// A repair by gotong-server doctor that stops the server from
		// starting is put back (it was backed up first), then one more try.
		msg, rerr := doctor.RevertPending(doctor.Env{Dir: dir})
		if msg == "" || rerr != nil {
			if rerr != nil {
				log.Printf("doctor: could not put back the last repair: %v", rerr)
			}
			fatal(fmt.Errorf("%s (run 'gotong-server doctor' to look for the cause)", st.Error))
		}
		log.Printf("the server did not start (%s); doctor: %s", st.Error, msg)
		b.Close()
		b = &backend.Backend{Version: Version, Backups: newServerBackups(dir, *backupDir, *keep)}
		b.Start(context.Background(), h)
		if st = b.Status(); !st.Ready && !st.NeedsKey {
			fatal(fmt.Errorf("%s (run 'gotong-server doctor' to look for the cause)", st.Error))
		}
	}
	// Started: the config files work. Keep a copy for doctor, and mark
	// doctor's repairs as working.
	if err := doctor.SaveLastGood(dir); err != nil {
		log.Printf("warning: could not save the last good config copies: %v", err)
	}
	doctor.ConfirmPending(dir)
	for name, e := range st.Info.MCPErrors {
		log.Printf("warning: MCP %s: %s", name, e)
	}

	pairing := &api.Pairing{Tokens: tokens}
	srv := &api.Server{Target: b, Hub: h, Tokens: tokens, Pairing: pairing, Version: Version, Log: log.Printf}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		b.Close()
		fatal(err)
	}
	aln, err := net.Listen("tcp", *adminAddr)
	if err != nil {
		b.Close()
		fatal(fmt.Errorf("setup page: %w", err))
	}
	adm := &adminServer{dir: dir, addr: aln.Addr().String(), apiAddr: ln.Addr().String(), token: adminTok,
		b: b, tokens: tokens, pairing: pairing}
	_ = os.WriteFile(filepath.Join(dir, adminAddrFile), []byte(aln.Addr().String()+"\n"), 0o600)
	ahs := &http.Server{Handler: adm.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := ahs.Serve(aln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("setup page: %v", err)
		}
	}()
	log.Printf("setup page: http://%s (open it with: gotong-server setup)", aln.Addr())
	if st.NeedsKey {
		log.Printf("waiting for an OpenRouter key or a local models address: run 'gotong-server setup' (or 'gotong-server set-key' / 'set-local-models')")
	}
	if len(devices) == 0 {
		log.Printf("no devices yet: make a pairing code on the setup page or with 'gotong-server pair'")
	}
	mux := http.NewServeMux()
	apiHandler := srv.Handler()
	mux.Handle("/v1/", apiHandler)
	mux.Handle("/healthz", apiHandler)
	mux.Handle("/", webui.Handler()) // the phone / browser app
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	zone, _ := time.Now().Zone()
	log.Printf("Gotong server %s listening on http://%s", Version, ln.Addr())
	if webui.Built() {
		log.Printf("web app: open http://%s on a phone or browser (for 'Add to Home Screen' use HTTPS: tailscale serve)", ln.Addr())
	} else {
		log.Printf("web app: not built into this binary (scripts/build-web.sh)")
	}
	log.Printf("data: %s · time zone: %s (%s) · %d device(s) · %d agents · %d tools",
		dir, time.Local, zone, len(devices), len(st.Agents), len(st.Info.Tools))

	bctx, stopBackups := context.WithCancel(context.Background())
	defer stopBackups()
	if *keep > 0 {
		go autoBackup(bctx, dir, *backupDir, *keep)
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-done
		log.Printf("stopping")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ahs.Shutdown(ctx)
		hs.Shutdown(ctx) // open event streams end when the process exits
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("serve: %v", err)
	}
	b.Close()
	log.Printf("stopped")
}

// warnAddr warns when the server would be reachable from the internet.
func warnAddr(addr string) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return
	}
	ip := net.ParseIP(host)
	switch {
	case host == "" || (ip != nil && ip.IsUnspecified()):
		log.Printf("warning: listening on all network interfaces. Prefer 127.0.0.1 or the Tailscale IP (100.x.y.z).")
	case ip != nil && !ip.IsLoopback() && !isTailscale(ip) && !ip.IsPrivate():
		log.Printf("warning: %s looks like a public address. Gotong is meant to be reached through Tailscale only.", host)
	}
}

// isTailscale reports whether ip is in Tailscale's 100.64.0.0/10 range.
func isTailscale(ip net.IP) bool {
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	return cgnat.Contains(ip)
}

func setKey() {
	if fi, _ := os.Stdin.Stat(); fi != nil && fi.Mode()&os.ModeCharDevice != 0 {
		fmt.Print("Paste your OpenRouter key and press Enter: ")
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fatal(err)
	}
	if err := app.SaveAPIKey(strings.TrimSpace(line)); err != nil {
		fatal(err)
	}
	fmt.Println("Saved. Restart gotong-server if it is running.")
}

// setLocalModels saves the local model server address (Ollama, LM Studio).
// With it, the server starts its agents even without an OpenRouter key.
func setLocalModels(dir string, args []string) {
	if len(args) != 1 {
		fatal(errors.New("usage: gotong-server set-local-models <address, e.g. http://127.0.0.1:11434/v1, or \"\" for off>"))
	}
	raw, err := app.SaveLocalURL(dir, args[0])
	if err != nil {
		fatal(err)
	}
	if raw == "" {
		fmt.Println("Local models turned off. Restart gotong-server if it is running.")
		return
	}
	fmt.Println("Saved " + raw + ". Restart gotong-server if it is running (or set it on the setup page, which needs no restart).")
}

// setTavilyKey saves the web search key. The server reads it at start.
func setTavilyKey() {
	if fi, _ := os.Stdin.Stat(); fi != nil && fi.Mode()&os.ModeCharDevice != 0 {
		fmt.Print("Paste your Tavily key (tvly-…) and press Enter, or just Enter to remove it: ")
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fatal(err)
	}
	key := strings.TrimSpace(line)
	if key == "" {
		if err := app.Keychain.Delete(config.TavilyKeySecret); err != nil {
			fatal(err)
		}
		fmt.Println("Removed. Restart gotong-server if it is running.")
		return
	}
	if strings.ContainsAny(key, " \t") {
		fatal(errors.New("the key should be one word, like tvly-…"))
	}
	if err := app.Keychain.Set(config.TavilyKeySecret, key); err != nil {
		fatal(err)
	}
	fmt.Println("Saved. Restart gotong-server if it is running; agents then get web_search.")
}

func token(tokens *api.Tokens, args []string) {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch {
	case args[0] == "add" && len(args) == 2:
		t, err := tokens.Add(args[1])
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Device %q added. Its token (shown only once):\n\n  %s\n\nPaste it into Gotong → Settings → Connection on that device.\n", args[1], t)
	case args[0] == "list":
		ds, err := tokens.List()
		if err != nil {
			fatal(err)
		}
		if len(ds) == 0 {
			fmt.Println("No devices.")
		}
		for _, d := range ds {
			fmt.Printf("%-20s added %s\n", d.Name, d.CreatedAt.Local().Format("2006-01-02 15:04"))
		}
	case args[0] == "revoke" && len(args) == 2:
		if err := tokens.Revoke(args[1]); err != nil {
			fatal(err)
		}
		fmt.Printf("Device %q removed.\n", args[1])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

// importData copies a desktop Gotong data folder into this server's folder.
func importData(dir string, args []string) {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	force := fs.Bool("force", false, "replace this server's existing chats")
	var src string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		src, args = args[0], args[1:]
	}
	fs.Parse(args)
	if src == "" && fs.NArg() > 0 {
		src = fs.Arg(0)
	}
	if src == "" {
		fatal(errors.New("usage: gotong-server import <folder> [-force]"))
	}
	if abs, err := filepath.Abs(src); err == nil {
		src = abs
	}
	if filepath.Clean(src) == filepath.Clean(dir) {
		fatal(errors.New("that is already this server's data folder"))
	}
	srcDB := config.DBPath(src)
	if _, err := os.Stat(srcDB); err != nil {
		fatal(fmt.Errorf("no gotong.db in %s", src))
	}
	dstDB := config.DBPath(dir)
	if _, err := os.Stat(dstDB); err == nil {
		if !*force {
			fatal(fmt.Errorf("%s already has chats; add -force to replace them (stop gotong-server first)", dir))
		}
		stamp := time.Now().Format("20060102-150405")
		for _, ext := range []string{"", "-wal", "-shm"} {
			if _, err := os.Stat(dstDB + ext); err == nil {
				if err := os.Rename(dstDB+ext, dstDB+ext+".before-import-"+stamp); err != nil {
					fatal(err)
				}
			}
		}
		fmt.Printf("Kept the old database as gotong.db.before-import-%s\n", stamp)
	}
	if err := sqlitestore.CopyFile(srcDB, dstDB); err != nil {
		fatal(fmt.Errorf("copy database: %w", err))
	}
	db, err := sqlitestore.Open(dstDB) // runs migrations if the copy is older
	if err != nil {
		fatal(fmt.Errorf("open copied database: %w", err))
	}
	chs, _ := db.ListChannels(context.Background())
	db.Close()
	fmt.Printf("Copied chats: %d channels and DMs.\n", len(chs))

	for _, name := range []string{"mcp.json", "agents.json"} {
		from, to := filepath.Join(src, name), filepath.Join(dir, name)
		b, err := os.ReadFile(from)
		if err != nil {
			continue
		}
		if _, err := os.Stat(to); err == nil && !*force {
			fmt.Printf("Skipped %s (already exists here; use -force to replace).\n", name)
			continue
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			fatal(err)
		}
		fmt.Printf("Copied %s.\n", name)
		if name == "mcp.json" {
			fmt.Println("  Check its commands and paths: they must exist on this machine.")
		}
	}
	fmt.Println("Not copied: the OpenRouter key (run 'gotong-server set-key') and desktop-only settings.")
}

func info(dir string, tokens *api.Tokens) {
	zone, _ := time.Now().Zone()
	fmt.Printf("data folder: %s\ntime zone:   %s (%s), now %s\n", dir, time.Local, zone, time.Now().Format("2006-01-02 15:04"))
	if _, err := os.Stat(config.DBPath(dir)); err == nil {
		fmt.Println("database:    yes")
	} else {
		fmt.Println("database:    not yet (created on first start, or use import)")
	}
	if _, err := config.LoadAPIKey(dir, app.Keychain); err == nil {
		fmt.Println("api key:     set")
	} else {
		fmt.Println("api key:     missing (run set-key)")
	}
	if k, err := app.Keychain.Get(config.TavilyKeySecret); (err == nil && strings.TrimSpace(k) != "") || os.Getenv("TAVILY_API_KEY") != "" {
		fmt.Println("web search:  on (Tavily key set)")
	} else {
		fmt.Println("web search:  off (run set-tavily-key to turn it on)")
	}
	ds, _ := tokens.List()
	fmt.Printf("devices:     %d\n", len(ds))
}
