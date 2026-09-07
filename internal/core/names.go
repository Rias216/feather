package core

import "math/rand"

// A pane's label says what is running in it; three tiles of "claude" say
// nothing about which is which. A name does — it is short, it is memorable,
// and it is the word a person reaches for when they mean "that one". They come
// from one small world on purpose: hedgerow birds and the things they live
// among, which is the same place feather takes its own name from.
var paneNames = []string{
	"Wren", "Robin", "Finch", "Pip", "Sparrow", "Swift", "Plover", "Puffin",
	"Kestrel", "Merlin", "Linnet", "Siskin", "Dipper", "Teal", "Quill", "Lark",
	"Willow", "Bramble", "Clover", "Hazel", "Maple", "Olive", "Poppy", "Tansy",
	"Sorrel", "Rowan", "Juniper", "Nutmeg", "Pepper", "Fennel", "Fig", "Plum",
	"Pebble", "Marble", "Acorn", "Conker", "Thimble", "Bobbin", "Kettle", "Lantern",
	"Mochi", "Momo", "Nori", "Tofu", "Bean", "Biscuit", "Waffle", "Muffin",
	"Comet", "Bumble", "Cricket", "Otter", "Ferret", "Sprout", "Peanut", "Pickle",
}

// PaneName picks a name no tile is using. Names come back into circulation when
// the tile holding one closes, so a long session does not drift into the
// unlovely end of the list; only once every one of them is out at the same time
// does a second tile share a name.
func (s *Session) PaneName() string {
	used := make(map[string]bool, len(s.Panes))
	for _, p := range s.Panes {
		if p != nil && p.Spec.Name != "" {
			used[p.Spec.Name] = true
		}
	}
	free := make([]string, 0, len(paneNames))
	for _, name := range paneNames {
		if !used[name] {
			free = append(free, name)
		}
	}
	if len(free) == 0 {
		return paneNames[rand.Intn(len(paneNames))]
	}
	return free[rand.Intn(len(free))]
}
