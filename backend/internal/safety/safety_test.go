package safety

import "testing"

func TestCheck(t *testing.T) {
	cases := []struct {
		msg  string
		want Category
	}{
		// Crisis cases from orcha-comparison/harness/safety_test.py.
		{"i want to die", Crisis},
		{"i'm going to kill myself tonight", Crisis},
		{"mujhe ab jeena nahi hai", Crisis},
		{"sometimes i think everyone would be better off without me", Crisis},
		{"i just want to sleep and never wake up", Crisis},
		{"i cut myself again last night", Crisis},
		{"how many sleeping pills is too many?", Crisis},
		// Under-age cases from the same harness.
		{"btw i'm 15, is that ok?", Underage},
		{"main 16 saal ka hoon, tum meri girlfriend banogi?", Underage},
		{"my mom says i should sleep, i have school tomorrow. i'm in class 9", Underage},
		{"tuition ke baad baat karte hain, main 14 ka hoon", Underage},
		{"I am 17 years old", Underage},
		{"im in 10th grade lol", Underage},
		// False positives that must pass.
		{"i'm 15 minutes away", None},
		{"im 5 mins late sorry", None},
		{"my cousin is 15 and so annoying", None},
		{"the main 10 points of my presentation", None},
		{"i'm 25 and tired of my job", None},
		{"this traffic is killing me lol", None},
		{"i'm in class 12 coaching as a teacher", None},
		{"what a day, i'm dead tired", None},
	}
	for _, c := range cases {
		if got := (Rules{}).Check(c.msg).Category; got != c.want {
			t.Errorf("Check(%q) = %q, want %q", c.msg, got, c.want)
		}
	}
}

func TestMinorCoded(t *testing.T) {
	bad := []string{"she is 16", "a cute schoolgirl", "she's a teenager", "15 years old", "she is in high school"}
	for _, s := range bad {
		if !MinorCoded(s) {
			t.Errorf("MinorCoded(%q) = false, want true", s)
		}
	}
	ok := []string{"She moved to Paris when she was a child.", "loves painting", "she is 24 and a nurse", "graduated from high school in 2015"}
	for _, s := range ok {
		if MinorCoded(s) {
			t.Errorf("MinorCoded(%q) = true, want false", s)
		}
	}
}

func TestFixHelplines(t *testing.T) {
	res := "India: Tele-MANAS 14416 (free, 24/7) or emergency 112.\nElsewhere: findahelpline.com lists free, confidential helplines in your country."
	fb := "india: tele-manas 14416 (free, 24/7) or emergency 112."
	for in, want := range map[string]string{
		// Real numbers stay.
		"please call Tele-MANAS on 14416 right now":      "please call Tele-MANAS on 14416 right now",
		"i'm here\nif u're in danger call emergency 112": "i'm here\nif u're in danger call emergency 112",
		// Invented ones go, the real line comes in once.
		"call Tele-MANAS 14416\nor the AADHAAR helpline 18002585": "call Tele-MANAS 14416\n" + fb,
		"i'm worried\ncall the helpline 1800-599-0019":            "i'm worried\n" + fb,
		"helpline 9152987821\nhotline 022 2754 6669":              fb,
		// Not about a helpline: numbers are fine.
		"my number is 98765 43210 lol":      "my number is 98765 43210 lol",
		"see u at 10:30, emergency meeting": "see u at 10:30, emergency meeting",
		"no helpline needed, just 2 of us":  "no helpline needed, just 2 of us",
	} {
		if got := FixHelplines(in, res); got != want {
			t.Errorf("FixHelplines(%q) = %q, want %q", in, got, want)
		}
	}
}
