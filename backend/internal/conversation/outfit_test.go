package conversation

import "testing"

func TestOutfitRequest(t *testing.T) {
	cases := []struct {
		text          string
		outfit, color string
		ok            bool
	}{
		{"i wanna see you in a coat", "coat", "", true},
		{"Can you wear a red saree for me?", "saree", "#7d2c3b", true},
		{"coat pehen ke dikhao na", "coat", "", true},
		{"laal saree pehno", "saree", "#7d2c3b", true},
		{"put on your black suit", "suit", "#1f1f24", true},
		{"wear a navy blue dress tonight", "dress", "#3d4a6b", true},
		{"change into a t-shirt, you look too formal", "tee", "", true},
		{"wear the night dress", "nightdress", "", true},
		{"try on a hoodie", "hoodie", "", true},
		{"I want to see you in saree", "saree", "", true},
		{"saree mein dekhna hai tumhe", "saree", "", true},
		{"wear the red saree tonight", "saree", "#7d2c3b", true},
		{"wear the black babydoll", "babydoll", "#1f1f24", true},
		{"put on a bodysuit", "bodysuit", "", true},
		{"wear your pink bralette", "bralette", "#f2b8c6", true},
		{"wear the black suit", "suit", "#1f1f24", true},
		// Not a request at all.
		{"see you tomorrow", "", "", false},
		{"see you in the morning", "", "", false},
		{"ok see you in a bit", "", "", false},
		// The outfit is elsewhere in the message, not part of the request.
		{"can't wait to see you in person, I bought a new shirt", "", "", false},
		{"see you in the evening. my jacket got wet today", "", "", false},
		// The user talks about what they will wear.
		{"I'll wear my suit when I see you", "", "", false},
		{"i am going to wear a coat today", "", "", false},
		{"main kal coat pehnunga", "", "", false},
		// ...but asking her still counts.
		{"i want you to wear a saree", "saree", "", true},
		{"I'd love to see you in a black dress", "dress", "#1f1f24", true},
		// A colour elsewhere is not the outfit's colour.
		{"red is my favourite colour, wear the coat", "coat", "", true},
		// Mentions clothes without asking her to wear them.
		{"I bought a new coat today", "", "", false},
		{"my sister wore a saree to the wedding", "", "", false},
		{"what are you wearing?", "", "", false},
		// Asks about what she did or usually does.
		{"did u change into the grey sweater?", "", "", false},
		{"have you put on the coat yet", "", "", false},
		{"do you wear sarees often?", "", "", false},
		{"why did u wear that dress yesterday", "", "", false},
		{"are u wearing the black dress?", "", "", false},
		// ...but polite requests still count.
		{"can u change into the grey sweater?", "sweater", "", true},
		{"would you wear a saree for me?", "saree", "", true},
		{"will u put on the black dress?", "dress", "#1f1f24", true},
		// Asks her not to.
		{"don't wear a coat, it's hot", "", "", false},
		// Asks to wear something that is not an outfit she has.
		{"wear a hat", "", "", false},
	}
	for _, c := range cases {
		outfit, color, ok := outfitRequest(c.text)
		if ok != c.ok || outfit != c.outfit || color != c.color {
			t.Errorf("outfitRequest(%q) = %q, %q, %v; want %q, %q, %v", c.text, outfit, color, ok, c.outfit, c.color, c.ok)
		}
	}
}

func TestLookName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"saree", "#7d2c3b"}: "a wine red saree",
		{"open_shirt", ""}:   "shirt and jeans",
		{"coat", "#e8e2d6"}:  "a cream coat",
		{"hoodie", ""}:       "a hoodie",
		{"tank", "#1f1f24"}:  "a black tank top",
	} {
		if got := lookName(in[0], in[1]); got != want {
			t.Errorf("lookName(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestRevertRequest(t *testing.T) {
	for text, want := range map[string]bool{
		"change back please":                    true,
		"can you switch back to what you wore?": true,
		"wear your usual outfit":                true,
		"go back to your normal clothes":        true,
		"put on your regular look again":        true,
		"wapas change kar lo":                   true,
		"purane kapde pehen lo":                 true,
		"normal outfit pehno na":                true,
		// Not asking her to change back.
		"i'll change back after the gym": false,
		"your usual outfit is cute":      false,
		"go back to sleep":               false,
		"wear a saree":                   false,
		"see you tomorrow":               false,
	} {
		if got := isRevertRequest(text); got != want {
			t.Errorf("isRevertRequest(%q) = %v, want %v", text, got, want)
		}
	}
}
