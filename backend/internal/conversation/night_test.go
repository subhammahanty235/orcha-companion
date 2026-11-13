package conversation

import (
	"testing"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
)

func TestIsCloser(t *testing.T) {
	yes := []string{"gn", "Good night baby", "good night jaan", "Bye", "byee", "ok", "okk",
		"yes will eat something proper, now go and sleep", "❤️", "😘😘", "love u", "so jao ab",
		"see you tomorrow", "Okay, babe now go, complete your sleep now"}
	no := []string{"you slept Jaan?", "then how you are replying btw", "i had a horrible day",
		"wait one more thing, did u eat?", "", "tell me about ur day first"}
	for _, s := range yes {
		if !isCloser(s) {
			t.Errorf("isCloser(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if isCloser(s) {
			t.Errorf("isCloser(%q) = true, want false", s)
		}
	}
}

func TestIsGoodnight(t *testing.T) {
	yes := []string{"good night jaan. sleep well, and eat something proper", "night babyy. sweet dreams",
		"gn 😴", "ok, so jao ab", "going to sleep now"}
	no := []string{"what did u eat", "night shift again?", ""}
	for _, s := range yes {
		if !isGoodnight(s) {
			t.Errorf("isGoodnight(%q) = false", s)
		}
	}
	for _, s := range no {
		if isGoodnight(s) {
			t.Errorf("isGoodnight(%q) = true", s)
		}
	}
}

func TestDecideNight(t *testing.T) {
	now := time.Date(2026, 11, 13, 23, 19, 0, 0, time.UTC)
	wake := time.Date(2026, 11, 14, 7, 0, 0, 0, time.UTC)
	half := func() float64 { return 0.5 }
	base := nightInput{now: now, nextWake: wake, night: true, herLastAt: now.Add(-time.Minute)}

	cases := []struct {
		name   string
		mod    func(*nightInput)
		want   nightAction
		wantAt time.Time
	}{
		{"mutual good night ends the night", func(in *nightInput) {
			in.state, in.herLast, in.userText = rhythm.Resting, "good night jaan, sleep well", "good night baby"
		}, noReply, time.Time{}},
		{"goodnight activity message counts", func(in *nightInput) {
			in.state, in.herLast, in.goodnightMsg, in.userText = rhythm.Resting, "rest well 😴", true, "bye"
		}, noReply, time.Time{}},
		{"a question after her good night still gets an answer", func(in *nightInput) {
			in.state, in.herLast, in.userText = rhythm.Resting, "good night jaan", "you slept jaan?"
		}, replyNow, time.Time{}},
		{"old good night does not count", func(in *nightInput) {
			in.state, in.herLast, in.herLastAt, in.userText = rhythm.Resting, "good night", now.Add(-3*time.Hour), "gn"
		}, replyNow, time.Time{}},
		{"closer in the daytime gets a reply", func(in *nightInput) {
			in.state, in.night, in.herLast, in.userText = rhythm.Available, false, "good night", "bye"
		}, replyNow, time.Time{}},
		{"asleep: closer gets nothing", func(in *nightInput) {
			in.state, in.userText = rhythm.Sleeping, "ok"
		}, noReply, time.Time{}},
		{"asleep: reply after waking", func(in *nightInput) {
			in.state, in.userText = rhythm.Sleeping, "you slept jaan?"
		}, replyLater, wake.Add(17*time.Minute + 30*time.Second)},
		{"asleep: third message in a row wakes her", func(in *nightInput) {
			in.state, in.userText, in.recentUser = rhythm.Sleeping, "hello??", 2
		}, replyLater, now.Add(5*time.Minute + 30*time.Second)},
		{"awake and chatting: normal reply", func(in *nightInput) {
			in.state, in.herLast, in.userText = rhythm.Available, "haha yes", "what are u doing"
		}, replyNow, time.Time{}},
	}
	for _, c := range cases {
		in := base
		c.mod(&in)
		got, at := decideNight(in, half)
		if got != c.want {
			t.Errorf("%s: action %v, want %v", c.name, got, c.want)
			continue
		}
		if c.want == replyLater && !at.Truncate(time.Minute).Equal(c.wantAt.Truncate(time.Minute)) {
			t.Errorf("%s: at %v, want ~%v", c.name, at, c.wantAt)
		}
	}
}
