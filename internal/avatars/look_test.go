package avatars

import (
	"fmt"
	"strings"
	"testing"
)

// A designed look is the same each time for one person, and a team's worth
// of them share no hair or feature, so no two faces read alike.
func TestDesignedLooksAreStableAndUnlikeEachOther(t *testing.T) {
	first, again := ChooseLook("ada", nil), ChooseLook("ada", nil)
	if first != again {
		t.Fatal("one person was designed two looks")
	}
	var taken []string
	seen := map[string]string{}
	for i := range 8 {
		who := fmt.Sprintf("member-%d", i)
		look := ChooseLook(who, taken)
		for _, trait := range traitsOf(t, who, look) {
			if other, ok := seen[trait]; ok {
				t.Fatalf("%s and %s share %q: %s", who, other, trait, look)
			}
			seen[trait] = who
		}
		taken = append(taken, look)
	}
}

// traitsOf are the traits of the look that was designed for seed.
func traitsOf(t *testing.T, seed, look string) []string {
	t.Helper()
	for try := range lookTries {
		if designed, traits := designLook(seed, try); designed == look {
			return traits
		}
	}
	t.Fatalf("%q is not a look designed for %s", look, seed)
	return nil
}

// A look the owner wrote counts as taken too, and when every trait is used
// up a look is still designed.
func TestADesignedLookAvoidsWhatIsTaken(t *testing.T) {
	free := ChooseLook("ada", nil)
	if again := ChooseLook("ada", []string{strings.ToUpper(free)}); again == free {
		t.Fatalf("a taken look was designed again: %s", again)
	}
	everything := strings.Join(lookHair, " hair, ") + " hair, " + strings.Join(lookCuts, ", ") + ", " + strings.Join(lookMark, ", ")
	if ChooseLook("ada", []string{everything}) == "" {
		t.Fatal("no look was designed once every trait was taken")
	}
	// With one try's traits taken in part, a look sharing fewer is chosen.
	first, traits := designLook("ada", 0)
	if got := ChooseLook("ada", []string{traits[0]}); got == first {
		t.Fatalf("a look sharing a taken trait was chosen over one sharing none: %s", got)
	}
	if got := Described("Green cap", nil); got != " Their look: Green cap" {
		t.Fatalf("a plain background should add nothing: %q", got)
	}
}

func TestTheBackdropIsPlainOneColourOrSplit(t *testing.T) {
	if Backdrop(nil) != "" {
		t.Fatal("a plain background should say nothing")
	}
	if one := Backdrop([]string{"#112233"}); !strings.Contains(one, "#112233") || strings.Contains(one, "diagonal") {
		t.Fatalf("one colour: %s", one)
	}
	if two := Backdrop([]string{"#112233", "#445566"}); !strings.Contains(two, "#112233 above") || !strings.Contains(two, "#445566 below") || !strings.Contains(two, "unless their look names one") {
		t.Fatalf("two colours: %s", two)
	}
}
