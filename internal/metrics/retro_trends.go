package metrics

import "sort"

// ThemeCard is a retro card as the recurring-themes computation sees it: where
// it was written (Order counts retros from the oldest, 0 up) and which earlier
// card, if any, its author said it repeats.
type ThemeCard struct {
	ID       int64
	RetroID  int64
	Order    int
	Sprint   string
	Column   string
	Body     string
	RepeatOf *int64
}

// Theme is a thing a team keeps coming back to: a chain of cards, each marked
// as a repeat of the one before, that spans two or more retros.
type Theme struct {
	// Text and Column are those of the latest card in the chain.
	Text   string `json:"text"`
	Column string `json:"column"`
	// Retros is how many different retros the theme appeared in.
	Retros int `json:"retros"`
	// Sprints names those retros' sprints, oldest first.
	Sprints []string `json:"sprints"`
}

// Themes finds the recurring themes. Two cards belong to one theme when one is
// marked as a repeat of the other, directly or through a chain; a theme needs
// cards in at least two retros. The most frequent come first, then the most recent.
func Themes(cards []ThemeCard) []Theme {
	parent := map[int64]int64{}
	byID := map[int64]ThemeCard{}
	for _, c := range cards {
		parent[c.ID] = c.ID
		byID[c.ID] = c
	}
	find := func(x int64) int64 {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, c := range cards {
		if c.RepeatOf == nil {
			continue
		}
		if _, ok := byID[*c.RepeatOf]; ok {
			parent[find(c.ID)] = find(*c.RepeatOf)
		}
	}
	groups := map[int64][]ThemeCard{}
	for _, c := range cards {
		root := find(c.ID)
		groups[root] = append(groups[root], c)
	}

	type ranked struct {
		theme  Theme
		latest int
	}
	var out []ranked
	for _, g := range groups {
		retros := map[int64]ThemeCard{} // one card stands for each retro
		for _, c := range g {
			if prev, ok := retros[c.RetroID]; !ok || c.ID > prev.ID {
				retros[c.RetroID] = c
			}
		}
		if len(retros) < 2 {
			continue
		}
		list := make([]ThemeCard, 0, len(retros))
		for _, c := range retros {
			list = append(list, c)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Order < list[j].Order })
		last := list[len(list)-1]
		th := Theme{Text: last.Body, Column: last.Column, Retros: len(list), Sprints: []string{}}
		for _, c := range list {
			th.Sprints = append(th.Sprints, c.Sprint)
		}
		out = append(out, ranked{th, last.Order})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.theme.Retros != b.theme.Retros {
			return a.theme.Retros > b.theme.Retros
		}
		if a.latest != b.latest {
			return a.latest > b.latest
		}
		return a.theme.Text < b.theme.Text
	})
	themes := make([]Theme, len(out))
	for i, r := range out {
		themes[i] = r.theme
	}
	return themes
}
