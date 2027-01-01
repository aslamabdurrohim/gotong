package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/webui"
)

func serve(dir string, tokens *api.Tokens, args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", DefaultAddr, "address to listen on (use your Tailscale IP to reach it from other devices)")
	adminAddr := fs.String("admin-addr", "", "setup page address, this computer only (default: 127.0.0.1 and the -addr port + 1)")
	backupDir := fs.String("backup-dir", "", "folder for the daily database backup (default: <data folder>/backups)")
	keep := fs.Int("backup-keep", 14, "daily backups to keep; 0 turns daily backups off")
	stopWait := fs.Duration("stop-wait", DefaultStopWait, "on stop, how long to wait for agent replies that are running (a second stop signal stops them at once)")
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
	b, st := startBackend(dir, h, *backupDir, *keep)

	pairing := &api.Pairing{Tokens: tokens}
	srv := &api.Server{Target: b, Hub: h, Tokens: tokens, Pairing: pairing, Version: Version, Log: log.Printf,
		Users: usersStore(dir),
		Address: func() string { // the Tailscale address, when the server is shared in the tailnet
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return tailscaleState(ctx, *addr).HTTPSURL
		}}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		b.Close()
		fatal(err)
	}
	srv.OAuthCallback = b.OAuthCallback
	srv.PushDecide = b.PushDecide
	b.OAuthBases = func() []string { // where an MCP sign-in may send the browser back
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		out := []string{"http://127.0.0.1:" + port, "http://localhost:" + port}
		if a := srv.Address(); a != "" {
			out = append(out, a)
		}
		return out
	}
	aln, err := net.Listen("tcp", *adminAddr)
	if err != nil {
		b.Close()
		fatal(fmt.Errorf("setup page: %w", err))
	}
	adm := &adminServer{dir: dir, addr: aln.Addr().String(), apiAddr: ln.Addr().String(), token: adminTok,
		b: b, tokens: tokens, pairing: pairing}
	ahs := startSetupPage(dir, adm, aln)

	mux := http.NewServeMux()
	apiHandler := srv.Handler()
	mux.Handle("/v1/", apiHandler)
	mux.Handle("/healthz", apiHandler)
	mux.Handle("/", webui.Handler()) // the phone / browser app
	// Bodies have their own deadline per route (api.bodyDeadline); no
	// WriteTimeout: the event stream stays open.
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: idleTimeout}
	logStartup(dir, ln.Addr(), st, len(devices))

	bctx, stopBackups := context.WithCancel(context.Background())
	defer stopBackups()
	if *keep > 0 {
		go autoBackup(bctx, dir, *backupDir, *keep)
	}

	done := make(chan os.Signal, 2)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-done
		waitForWork(b, done, *stopWait)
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

// startBackend starts the agents. When they can't start right after a
// repair by gotong-server doctor, it puts that repair back (it was backed
// up first) and tries once more. After a good start it keeps copies of
// the config files for doctor.
func startBackend(dir string, h *hub.Hub, backupDir string, keep int) (*backend.Backend, backend.Status) {
	b := &backend.Backend{Version: Version, Backups: newServerBackups(dir, backupDir, keep)}
	b.Start(context.Background(), h)
	st := b.Status()
	if !st.Ready && !st.NeedsKey {
		msg, rerr := doctor.RevertPending(doctor.Env{Dir: dir})
		if msg == "" || rerr != nil {
			if rerr != nil {
				log.Printf("doctor: could not put back the last repair: %v", rerr)
			}
			fatal(fmt.Errorf("%s (run 'gotong-server doctor' to look for the cause)", st.Error))
		}
		log.Printf("the server did not start (%s); doctor: %s", st.Error, msg)
		b.Close()
		b = &backend.Backend{Version: Version, Backups: newServerBackups(dir, backupDir, keep)}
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
	return b, st
}

// idleTimeout closes a kept-alive connection that sends nothing new.
const idleTimeout = 2 * time.Minute

// startSetupPage serves the setup page on aln (this computer only) and
// notes its address for 'gotong-server setup'.
func startSetupPage(dir string, adm *adminServer, aln net.Listener) *http.Server {
	_ = os.WriteFile(filepath.Join(dir, adminAddrFile), []byte(aln.Addr().String()+"\n"), 0o600)
	ahs := &http.Server{Handler: adm.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: idleTimeout}
	go func() {
		if err := ahs.Serve(aln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("setup page: %v", err)
		}
	}()
	log.Printf("setup page: http://%s (open it with: gotong-server setup)", aln.Addr())
	return ahs
}

// logStartup says in the log where the server is and what it has.
func logStartup(dir string, addr net.Addr, st backend.Status, devices int) {
	if st.NeedsKey {
		log.Printf("waiting for an OpenRouter key or a local models address: run 'gotong-server setup' (or 'gotong-server set-key' / 'set-local-models')")
	}
	if devices == 0 {
		log.Printf("no devices yet: make a pairing code on the setup page or with 'gotong-server pair'")
	}
	zone, _ := time.Now().Zone()
	log.Printf("Gotong server %s listening on http://%s", Version, addr)
	if webui.Built() {
		log.Printf("web app: open http://%s on a phone or browser (for 'Add to Home Screen' use HTTPS: tailscale serve)", addr)
	} else {
		log.Printf("web app: not built into this binary (scripts/build-web.sh)")
	}
	log.Printf("data: %s · time zone: %s (%s) · %d device(s) · %d agents · %d tools",
		dir, time.Local, zone, devices, len(st.Agents), len(st.Info.Tools))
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

// DefaultStopWait is how long a stopping server waits for agent work in
// progress. The service files give the server a little more than this
// (launchd ExitTimeOut, systemd TimeoutStopSec), so it is not killed first.
const DefaultStopWait = 60 * time.Minute

// waitForWork is the graceful stop: no new agent work starts, and the
// server waits for the replies in progress (and the ones queued behind
// them) to finish. The app keeps working meanwhile, so you can watch them
// or press Stop. A second stop signal, or the wait limit, stops them at
// once; they end as "stopped" and keep what they wrote.
func waitForWork(b *backend.Backend, again <-chan os.Signal, limit time.Duration) {
	b.StopStarting()
	n := b.Working()
	if n == 0 {
		log.Printf("stopping")
		return
	}
	log.Printf("stopping: waiting for %d agent repl%s to finish (stop again to stop them now)", n, plural(n, "y", "ies"))
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	deadline := time.After(limit)
	last := n
	for {
		select {
		case <-tick.C:
			n = b.Working()
			if n == 0 {
				log.Printf("stopping: the agents finished their work")
				return
			}
			if n != last {
				log.Printf("stopping: %d agent repl%s still working", n, plural(n, "y", "ies"))
				last = n
			}
		case <-again:
			log.Printf("stopping now: stopping %d agent repl%s", n, plural(n, "y", "ies"))
			cancelAndWait(b)
			return
		case <-deadline:
			log.Printf("stopping: waited %s; stopping %d agent repl%s", limit, n, plural(n, "y", "ies"))
			cancelAndWait(b)
			return
		}
	}
}

// cancelAndWait stops every reply and gives them a moment to save.
func cancelAndWait(b *backend.Backend) {
	b.CancelAll()
	for i := 0; i < 50 && b.Working() > 0; i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
