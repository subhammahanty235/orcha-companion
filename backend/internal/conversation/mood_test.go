package conversation

import "testing"

func TestMoodTrigger(t *testing.T) {
	cases := []struct {
		user, reply string
		want        bool
	}{
		// Her reply: she is getting naked.
		{"", "I am getting naked", true},
		{"", "I'm getting naked now", true},
		{"", "I am going to get naked", true},
		{"", "I'm taking my clothes off", true},
		{"", "main kapde utaar rahi hoon", true},
		{"", "main ab nangi ho rahi hoon", true},

		// Negative / unrelated replies.
		{"", "I am so happy right now!", false},
		{"", "honestly im sooo happy", false},
		{"", "I'm not getting naked", false},
		{"", "are you getting naked?", false},

		// User: wants to see her naked.
		{"I want to see you naked", "", true},
		{"i wanna see u naked", "", true},
		{"I'd love to see you naked", "", true},
		{"Can I see you without clothes?", "", true},
		{"tumhe nanga dekhna hai", "", true},
		{"main tumhe bina kapdo ke dekhna chahta hoon", "", true},

		// User talking about himself: should not trigger her.
		{"I am getting naked", "", false},
		{"I want to get naked", "", false},
		{"I am taking my clothes off", "", false},

		// User asking unrelated things.
		{"I want to see you happy", "", false},
		{"I want you to be happy", "", false},
		{"Are you getting naked?", "", false},
	}

	for _, c := range cases {
		if got := moodTrigger(c.user, c.reply); got != c.want {
			t.Errorf(
				"moodTrigger(%q, %q) = %v, want %v",
				c.user,
				c.reply,
				got,
				c.want,
			)
		}
	}
}
