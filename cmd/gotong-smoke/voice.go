package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/app"
)

// voiceCheck speaks a sentence with macOS's `say`, turns it into an m4a
// file (the format an iPhone records) and sends it to the real
// speech-to-text model. Run it with: go run ./cmd/gotong-smoke -voice
func voiceCheck(a *app.App) error {
	say, err := exec.LookPath("say")
	if err != nil {
		return errors.New("needs macOS's say command")
	}
	dir, err := os.MkdirTemp("", "gotong-voice-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	aiff, m4a := filepath.Join(dir, "note.aiff"), filepath.Join(dir, "note.m4a")
	if out, err := exec.Command(say, "-o", aiff, "Please buy milk and bread tomorrow morning.").CombinedOutput(); err != nil {
		return fmt.Errorf("say: %v %s", err, out)
	}
	if out, err := exec.Command("afconvert", "-f", "m4af", "-d", "aac", aiff, m4a).CombinedOutput(); err != nil {
		return fmt.Errorf("afconvert: %v %s", err, out)
	}
	data, err := os.ReadFile(m4a)
	if err != nil {
		return err
	}
	tr, err := a.Transcribe(context.Background(), base64.StdEncoding.EncodeToString(data), "m4a")
	if err != nil {
		return err
	}
	fmt.Printf("      model %s heard: %q (%.1f s, $%.5f)\n", a.Voice().Model, tr.Text, tr.Seconds, tr.CostUSD)
	low := strings.ToLower(tr.Text)
	for _, w := range []string{"milk", "bread", "tomorrow"} {
		if !strings.Contains(low, w) {
			return fmt.Errorf("the text misses %q", w)
		}
	}
	return nil
}
