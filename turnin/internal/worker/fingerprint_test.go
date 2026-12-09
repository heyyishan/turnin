package worker

import "testing"

func TestRenamedSource(t *testing.T) {
	a := fingerprint(tokenize("int add(int a,int b) { return a+b; }", true), 5, 4)
	b := fingerprint(tokenize("int sum(int x,int y){ /*note*/ return x+y;}", true), 5, 4)
	score, matches := compare(a, b)
	if score != 100 || len(matches) == 0 {
		t.Fatalf("score=%v matches=%v", score, matches)
	}
}
func TestNoEvidenceForShortFile(t *testing.T) {
	a := fingerprint(tokenize("hi", false), 5, 4)
	if score, _ := compare(a, a); score != 0 {
		t.Fatal(score)
	}
}
