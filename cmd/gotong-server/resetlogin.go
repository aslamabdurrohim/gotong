package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/auth"
)

// usersStore is the accounts file in the data folder.
func usersStore(dir string) *auth.Store {
	return &auth.Store{Path: filepath.Join(dir, "users.json")}
}

// resetLoginCmd is for an owner who lost their password or their 2FA phone.
// It only runs on the server itself (it needs the data folder), so it is
// as safe as the setup page.
//
//	gotong-server reset-login        new password (read from stdin), 2FA off
//	gotong-server reset-login -off   no accounts: sign-in is off, paired devices only
func resetLoginCmd(dir string, tokens *api.Tokens, args []string) {
	users := usersStore(dir)
	if len(args) == 1 && (args[0] == "-off" || args[0] == "--off") {
		if err := users.RemoveAll(); err != nil {
			fatal(err)
		}
		fmt.Println("Sign-in is off: paired devices get in without a password, as before. Set it up again in the app: Settings → Account.")
		return
	}
	if len(args) != 0 {
		fatal(errors.New("usage: gotong-server reset-login [-off]"))
	}
	owner, ok := users.Owner()
	if !ok {
		fatal(errors.New("this server has no owner account; set up sign-in in the app (Settings → Account)"))
	}
	if fi, _ := os.Stdin.Stat(); fi != nil && fi.Mode()&os.ModeCharDevice != 0 {
		fmt.Printf("New password for %s (at least %d characters), then Enter: ", owner.Username, auth.MinPassword)
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fatal(err)
	}
	if err := users.ResetLogin(owner.ID); err != nil {
		fatal(err)
	}
	if err := users.SetPassword(owner.ID, strings.TrimRight(line, "\r\n")); err != nil {
		fatal(err)
	}
	// Whoever signed in with the old password signs in again.
	if err := tokens.RevokeSessions(owner.ID, ""); err != nil {
		fatal(err)
	}
	fmt.Printf("Done: %s has a new password, 2FA is off and signed-in sessions ended. Turn 2FA on again in Settings → Account.\n", owner.Username)
}
