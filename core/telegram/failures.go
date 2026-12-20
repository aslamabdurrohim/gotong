package telegram

import (
	"context"
	"log"

	"github.com/aslamabdurrohim/gotong/core/service"
)

type failedRun struct {
	handle, err string
}

// reportFailure tells you an agent stopped with an error, with a
// Diagnose button when an agent can diagnose (Can build agents).
func (b *Bridge) reportFailure(ctx context.Context, bt *bot, chatID int64, handle string, end service.RunEnd) {
	text := escape("@" + handle + " stopped with an error: " + end.Error)
	s := Send{ChatID: chatID, Text: text}
	if b.doctorFor(handle) != "" {
		b.mu.Lock()
		b.failed[end.RunID] = failedRun{handle: handle, err: end.Error}
		b.failedRuns = append(b.failedRuns, end.RunID)
		for len(b.failedRuns) > 20 {
			delete(b.failed, b.failedRuns[0])
			b.failedRuns = b.failedRuns[1:]
		}
		b.mu.Unlock()
		s.Keyboard = &Keyboard{Rows: [][]Button{{{Text: "Diagnose", Data: "dg:" + end.RunID}}}}
	}
	if _, err := b.sendWithRetry(ctx, bt, s); err != nil {
		log.Printf("telegram: @%s: %v", bt.handle, err)
	}
}

// doctorFor picks the agent that diagnoses a failure of handle: one that
// can build agents (it has the diagnose tool), another one if there is.
func (b *Bridge) doctorFor(handle string) string {
	svc := b.service()
	if svc == nil {
		return ""
	}
	pick := ""
	for _, a := range svc.Agents() {
		if !a.CanBuildAgents {
			continue
		}
		if a.Handle != handle {
			return a.Handle
		}
		pick = a.Handle
	}
	return pick
}

// diagnose answers a Diagnose tap: it asks the doctor agent in its DM in
// Gotong, like the app's Diagnose button (there you see the answer and
// approve any repair).
func (b *Bridge) diagnose(ctx context.Context, bt *bot, q *CallbackQuery, runID string, chatID int64) {
	b.mu.Lock()
	f, ok := b.failed[runID]
	delete(b.failed, runID)
	b.mu.Unlock()
	svc := b.service()
	doc := b.doctorFor(f.handle)
	if !ok || svc == nil || doc == "" {
		_ = bt.client.AnswerCallback(ctx, q.ID, "Already asked, or too old.")
		return
	}
	text := "@" + f.handle + " stopped with this error:\n" + f.err + "\nFind the cause and tell me how to fix it."
	if _, err := svc.Send(service.DMChannelID(doc), "", text); err != nil {
		_ = bt.client.AnswerCallback(ctx, q.ID, "Could not ask @"+doc+".")
		return
	}
	_ = bt.client.AnswerCallback(ctx, q.ID, "Asked @"+doc+".")
	b.reply(ctx, bt, chatID, "Asked @"+doc+" to find the cause. Its answer is in Gotong, in your chat with @"+doc+".")
}
