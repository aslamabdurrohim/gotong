package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// MaxExportBytes is the biggest Markdown export sent at once. The whole
// text goes to the device in one RPC answer, so a huge channel would use a
// lot of memory on a phone; parts can come later if people need them.
const MaxExportBytes = 8 << 20

// exportTimeLayout is how times look in an export: the server's own time
// zone, the same clock the app shows (the server and the app usually run on
// the same computer).
const exportTimeLayout = "2006-01-02 15:04"

// ExportChannel returns a channel or DM as Markdown: every top-level
// message, oldest first, each followed by its thread replies as a quote.
func (s *Service) ExportChannel(channelID string) (string, error) {
	return exportChannel(context.Background(), s.st, channelID, time.Now(), time.Local)
}

// exportChannel does the work of ExportChannel. now and loc are parameters
// so tests get the same text every time.
func exportChannel(ctx context.Context, st store.Store, channelID string, now time.Time, loc *time.Location) (string, error) {
	ch, err := st.GetChannel(ctx, channelID)
	if errors.Is(err, store.ErrNotFound) {
		return "", errors.New("this channel doesn't exist any more. It may have been deleted; pick another channel")
	}
	if err != nil {
		return "", err
	}
	// ListMessages gives the newest `limit` messages; ask for all of them.
	top, err := st.ListMessages(ctx, channelID, math.MaxInt32)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	if ch.Kind == store.KindDM {
		fmt.Fprintf(&b, "# @%s (direct message)\n\n", ch.Name)
	} else {
		fmt.Fprintf(&b, "# #%s\n\n", ch.Name)
	}
	fmt.Fprintf(&b, "Exported on %s\n", now.In(loc).Format(exportTimeLayout+" MST"))
	if ch.Project != "" {
		fmt.Fprintf(&b, "\nProject: %s\n", ch.Project)
	}
	if len(top) == 0 {
		b.WriteString("\nNo messages yet.\n")
	}
	tooBig := fmt.Errorf("#%s is too big to export at once (more than %d MB of text)", ch.Name, MaxExportBytes>>20)
	for _, m := range top {
		b.WriteString("\n---\n\n")
		b.WriteString(exportMessage(m, loc))
		if m.ReplyCount > 0 {
			thread, err := st.ListThread(ctx, m.ID)
			if err != nil {
				return "", err
			}
			for _, r := range thread[1:] { // thread[0] is m itself
				b.WriteString("\n")
				b.WriteString(quote(exportMessage(r, loc)))
			}
		}
		// Check as we go, so a huge channel stops early instead of
		// filling memory.
		if b.Len() > MaxExportBytes {
			return "", tooBig
		}
	}
	return b.String(), nil
}

// exportMessage is one message: a name and time line, then the text,
// files and reactions, ending with a newline.
func exportMessage(m Message, loc *time.Location) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** · %s", exportAuthor(m), m.CreatedAt.In(loc).Format(exportTimeLayout))
	if m.Status == store.StatusDeleted {
		// The store already dropped the text and files; say only that.
		b.WriteString("\n\nThis message was deleted.\n")
		return b.String()
	}
	if m.PinnedAt != nil {
		b.WriteString(" (pinned)")
	}
	if m.EditedAt != nil {
		b.WriteString(" (edited)")
	}
	b.WriteString("\n")
	if text := strings.TrimRight(m.Text, " \t\r\n"); text != "" {
		b.WriteString("\n" + text + "\n")
	}
	if len(m.Files) > 0 {
		b.WriteString("\nFiles:\n")
		for _, f := range m.Files {
			fmt.Fprintf(&b, "- %s (%s)\n", f.Name, exportSize(f.Size))
		}
	}
	if len(m.Reactions) > 0 {
		b.WriteString("\nReactions: " + strings.Join(m.Reactions, " ") + "\n")
	}
	return b.String()
}

// exportAuthor names who wrote a message, like the app does: @handle for
// agents and @you for you; scheduled tasks and links by their name.
func exportAuthor(m Message) string {
	switch m.AuthorType {
	case "user", "agent":
		return "@" + m.Author
	case "system":
		return "Gotong"
	default:
		return m.Author
	}
}

// exportSize writes a file size like the app does.
func exportSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

// quote puts "> " before every line (only ">" before empty lines, so the
// file has no spaces at line ends).
func quote(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		if l == "" {
			lines[i] = ">"
		} else {
			lines[i] = "> " + l
		}
	}
	return strings.Join(lines, "\n") + "\n"
}
