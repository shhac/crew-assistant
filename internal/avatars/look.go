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
		pick := picker(seed, try)
		hair, cut, mark := pick(lookHair), pick(lookCuts), pick(lookMark)
		look := fmt.Sprintf("In their %s, with %s skin, %s hair in %s, and %s.", pick(lookAges), pick(lookSkin), hair, cut, mark)
		shared := 0
		for _, trait := range []string{hair + " hair", cut, mark} {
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

// picker draws traits for one try at a seed's look, each from its own
// stretch of the hash.
func picker(seed string, try int) func([]string) string {
	h := fnv.New64a()
	h.Write([]byte(seed + "/" + strconv.Itoa(try)))
	n := h.Sum64()
	return func(from []string) string {
		choice := from[n%uint64(len(from))]
		n = n/uint64(len(from)) ^ n<<7
		return choice
	}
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
