package conversation

import "testing"

func TestSummaryProblem(t *testing.T) {
	in := "CURRENT SUMMARY:\n(empty)\n\nNEW MESSAGES:\n(wed 21:30) User: interview at flipkart on thu at 11\n(wed 21:31) Companion: u'll do great\n"
	for sum, want := range map[string]string{
		"he has a flipkart interview on thu at 11; she said he will do great.": "",
		"he has a flipkart interview on thu at 11 with 3 rounds.":              "number not in the messages",
		"he has an interview tomorrow at 11.":                                  "today/tomorrow",
		"":                                                                     "empty",
		"on wed 21:30 he said his interview is thu morning; she cheered him on.": "",
	} {
		if got := summaryProblem(sum, in); got != want {
			t.Errorf("summaryProblem(%q) = %q, want %q", sum, got, want)
		}
	}
}

func TestDropInvented(t *testing.T) {
	in := "(wed 21:30) User: interview on thu at 11"
	got := dropInvented("he has an interview on thu at 11. it pays 40 lakh; she is proud. he is nervous.", in)
	want := "he has an interview on thu at 11. she is proud. he is nervous."
	if got != want {
		t.Errorf("dropInvented = %q, want %q", got, want)
	}
}
