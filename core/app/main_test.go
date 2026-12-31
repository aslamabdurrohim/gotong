package app

import (
	"os"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// TestMain keeps every test away from the computer's real keychain: the
// owner's Mac has his real keys in it.
func TestMain(m *testing.M) {
	Keychain = &secrets.Mem{}
	os.Exit(m.Run())
}
