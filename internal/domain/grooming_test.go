package domain

import "testing"

func ip(n int) *int { return &n }

func TestStats(t *testing.T) {
	cases := []struct {
		name      string
		votes     []*int
		count     int
		unsure    int
		low, high int
		avg       float64
		median    float64
		consensus bool
		suggested int
	}{
		{"consensus", []*int{ip(5), ip(5), ip(5)}, 3, 0, 5, 5, 5, 5, true, 5},
		{"spread rounds average", []*int{ip(2), ip(3), ip(8)}, 3, 0, 2, 8, 13.0 / 3, 3, false, 5},
		{"even median", []*int{ip(1), ip(3)}, 2, 0, 1, 3, 2, 2, false, 2},
		{"unsure ignored", []*int{ip(3), nil, ip(5), nil}, 2, 2, 3, 5, 4, 4, false, 5},
	}
	for _, c := range cases {
		st := Stats(c.votes)
		if st.Count != c.count || st.Unsure != c.unsure || *st.Low != c.low || *st.High != c.high ||
			*st.Median != c.median || st.Consensus != c.consensus || *st.Suggested != c.suggested ||
			*st.Spread != c.high-c.low || abs(*st.Average-c.avg) > 1e-9 {
			t.Errorf("%s: %+v", c.name, st)
		}
	}
}

func TestStatsWithoutNumbers(t *testing.T) {
	st := Stats([]*int{nil, nil})
	if st.Unsure != 2 || st.Count != 0 || st.Average != nil || st.Suggested != nil || st.Consensus {
		t.Errorf("all-? stats = %+v", st)
	}
	if st := Stats(nil); st.Count != 0 || st.Suggested != nil {
		t.Errorf("empty stats = %+v", st)
	}
}

func TestValidateDeckValue(t *testing.T) {
	for _, v := range Deck {
		if err := ValidateDeckValue(v); err != nil {
			t.Errorf("%d rejected: %v", v, err)
		}
	}
	for _, v := range []int{0, 4, 21, -1} {
		if ValidateDeckValue(v) == nil {
			t.Errorf("%d accepted", v)
		}
	}
}
