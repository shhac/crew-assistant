package avatars

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
)

// The traits a designed look is put together from. Every feature is large
// enough to show in a face 20 pixels across.
var (
	lookAges = []string{"twenties", "thirties", "forties", "fifties", "sixties"}
	lookSkin = []string{"pale", "light", "olive", "tan", "warm brown", "deep brown"}
	lookHair = []string{"black", "dark brown", "chestnut", "sandy blond", "platinum", "silver", "copper red", "auburn", "violet", "teal", "cobalt blue", "rose pink"}
	lookCuts = []string{"a short crop", "a sleek bob", "long straight hair", "a high ponytail", "a cloud of tight curls", "loose shoulder-length waves", "a tall quiff", "two long braids", "a messy top-knot", "a buzz cut", "a round afro", "a swept-back undercut"}
	lookMark = []string{"big over-ear headphones", "a wide-brimmed hat", "a knitted beanie", "a bold white streak through the hair", "a full beard", "a bright headscarf", "thick square glasses", "a flat cap", "a big bow on top", "a bandana headband", "goggles pushed up on the forehead", "a thick moustache", "a baseball cap worn backwards", "a flower crown"}
)

// lookTries is how many looks ChooseLook weighs against those taken.
const lookTries = 32

// ChooseLook designs a look for whoever seed names, the same every time,
// and as unlike the looks already taken as it can find: left to choose for
// itself, a model draws nearly the same face for everyone. The look reads
// like one the owner might have written, so they can edit it afterwards.
func ChooseLook(seed string, taken []string) string {
	others := strings.ToLower(strings.Join(taken, "\n"))
	best, fewest := "", -1
	for try := range lookTries {
		look, traits := designLook(seed, try)
		shared := 0
		for _, trait := range traits {
			if strings.Contains(others, trait) {
				shared++
			}
		}
		if shared == 0 {
			return look
		}
		if fewest < 0 || shared < fewest {
			best, fewest = look, shared
		}
	}
	return best
}

// designLook is one try at a look for seed, and the traits of it that no
// one else on the team should share: its hair colour, its cut and its
// feature. The hash is spent a trait at a time, in this order, which a
// seed's look depends on.
func designLook(seed string, try int) (look string, traits []string) {
	h := fnv.New64a()
	h.Write([]byte(seed + "/" + strconv.Itoa(try)))
	n := h.Sum64()
	pick := func(from []string) string {
		choice := from[n%uint64(len(from))]
		n /= uint64(len(from))
		return choice
	}
	hair, cut, mark := pick(lookHair)+" hair", pick(lookCuts), pick(lookMark)
	return fmt.Sprintf("In their %s, with %s skin, %s in %s, and %s.", pick(lookAges), pick(lookSkin), hair, cut, mark), []string{hair, cut, mark}
}

// Described ends a character with what is behind the face and its look.
func Described(look string, colors []string) string {
	out := ""
	if backdrop := Backdrop(colors); backdrop != "" {
		out = " " + backdrop
	}
	return out + " Their look: " + look
}

// Backdrop says what is behind the face: one flat colour, or two meeting
// on a diagonal, which tell a member's role and model apart at a glance.
// With no colours it says nothing, and the style's plain background stands.
func Backdrop(colors []string) string {
	switch len(colors) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("Background, unless their look names one: one flat colour, %s.", colors[0])
	}
	return fmt.Sprintf("Background, unless their look names one: two flat colours split by one straight diagonal from the bottom-left corner to the top-right corner, half each, %s above and to the left of the line and %s below and to the right.", colors[0], colors[1])
}
