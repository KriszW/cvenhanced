package extract

// Mention is a technology found in a text and how often it was found.
type Mention struct {
	Name  string
	Count int
}

// TechMentions returns the dictionary's technologies a text mentions, in order of first
// appearance, with how often each is mentioned, matched as in a description (TechStack) but
// counted and without the implied technologies: what a CV says, for the search profile's
// suggestions (D-27).
func TechMentions(text string) []Mention {
	var out []Mention
	index := map[string]int{}
	for _, t := range techDict().match(text) {
		if at, ok := index[t.Name]; ok {
			out[at].Count++
			continue
		}
		index[t.Name] = len(out)
		out = append(out, Mention{Name: t.Name, Count: 1})
	}
	return out
}
