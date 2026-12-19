package main

// gotong-server doctor: checks the data folder and offers fixes. See
// core/doctor. Every fix backs up the files it changes first (undo with
// -undo); a fix that stops the server from starting is put back by itself
// at the next start (serve calls doctor.RevertPending).

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
)

func doctorEnv(dir, addr string) doctor.Env {
	return doctor.Env{
		Dir:       dir,
		HealthURL: "http://" + addr + "/healthz",
		KeySet: func() bool {
			_, err := config.LoadAPIKey(dir, app.Keychain)
			return err == nil
		},
		DBCheck: sqlitestore.QuickCheck,
	}
}

func doctorCmd(dir string, args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	fix := fs.Bool("fix", false, "offer each repair and ask before making it")
	undo := fs.Bool("undo", false, "put back the files from before the last repair")
	asJSON := fs.Bool("json", false, "print the findings as JSON")
	addr := fs.String("addr", DefaultAddr, "the server's address, to see if it runs")
	fs.Parse(args)
	e := doctorEnv(dir, *addr)

	if *undo {
		msg, err := doctor.Undo(e)
		if err != nil {
			fatal(err)
		}
		fmt.Println(msg, "Restart the server to use it.")
		return
	}
	findings := doctor.Run(e)
	if *asJSON {
		b, _ := json.MarshalIndent(findings, "", "  ")
		fmt.Println(string(b))
	} else {
		printFindings(findings)
	}
	if *fix {
		offerFixes(e, findings)
	} else if hasFix(findings) && !*asJSON {
		fmt.Println("\nTo repair: gotong-server doctor -fix (asks before each change, backs up first)")
	}
	if doctor.Worst(doctor.Run(e)) == doctor.Problem {
		os.Exit(1)
	}
}

var statusMark = map[doctor.Status]string{doctor.OK: "ok     ", doctor.Warn: "WARNING", doctor.Problem: "PROBLEM"}

func printFindings(fs []doctor.Finding) {
	for _, f := range fs {
		line := fmt.Sprintf("%s  %s", statusMark[f.Status], f.Title)
		if f.Detail != "" {
			line += ": " + f.Detail
		}
		fmt.Println(line)
		if f.Fix != nil {
			fmt.Printf("         fix: %s (%s)\n", f.Fix.Label, f.Fix.Change)
		}
	}
}

func hasFix(fs []doctor.Finding) bool {
	for _, f := range fs {
		if f.Fix != nil {
			return true
		}
	}
	return false
}

// offerFixes asks y/N for each repair. Without a terminal it changes nothing.
func offerFixes(e doctor.Env, fs []doctor.Finding) {
	if !hasFix(fs) {
		fmt.Println("\nNothing to repair.")
		return
	}
	if st, err := os.Stdin.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		fmt.Println("\n-fix asks before each change: run it in a terminal.")
		return
	}
	in := bufio.NewReader(os.Stdin)
	for _, f := range fs {
		if f.Fix == nil {
			continue
		}
		fmt.Printf("\n%s?\n  %s\n  (the files are backed up first) [y/N] ", f.Fix.Label, f.Fix.Change)
		ans, _ := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
			fmt.Println("  skipped")
			continue
		}
		msg, err := doctor.Apply(e, f.Fix.ID)
		if err != nil {
			fmt.Println("  failed:", err)
			continue
		}
		fmt.Println("  " + msg)
	}
}
