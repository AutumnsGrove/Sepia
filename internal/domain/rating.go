// Package domain is Sepia's pure core: ratings, dates, spans, format cues, titles, merges and the save guards.
//
// Nothing here does I/O, reads a clock or touches a global. Every function is a plain transformation of data, so
// the rules that protect the operator's own words can be tested exhaustively and fuzzed (docs/BUILD.md 4).
//
// The rule this package exists for is invariant 1: a saved body is made only of text that exists in the
// operator's own messages. The span locator in spans.go is the proof, and it is the most heavily tested code in
// the project.
package domain

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rating is a quarter-star value as an integer, 1 to 20, plus how it was found. It is never a float: 4.75 in
// binary floating point is not always 4.75, and the stored value must compare and sort exactly
// (PLAN.md 6).
type Rating struct {
	// Quarters is the value in quarter-stars, 1 to 20. Zero means no rating.
	Quarters int
	// Status says how the value was read, so the card can show what it stored.
	Status RatingStatus
}

// RatingStatus is how a rating was found in a message.
type RatingStatus string

const (
	// RatingNone means no rating was written.
	RatingNone RatingStatus = "none"
	// RatingVague means a rating-ish phrase that cannot be pinned down, so the agent asks instead of guessing.
	RatingVague RatingStatus = "vague"
	// RatingStated means the value landed exactly on a quarter.
	RatingStated RatingStatus = "stated"
	// RatingSnapped means the value was off a quarter and was snapped to the nearest one.
	RatingSnapped RatingStatus = "snapped"
)

const (
	// MinRating is the lowest quarter-star value, 0.25.
	MinRating = 1
	// MaxRating is the highest quarter-star value, 5.0.
	MaxRating = 20
	// RatingScale is stored beside every rating so the scale can change later without a migration.
	RatingScale = "quarter_stars_20"
	// maxRatingScan bounds the text the parser looks at. Longer input is refused, never truncated silently.
	maxRatingScan = 8000
)

var (
	reVagueBit     = regexp.MustCompile(`\band an? (bit|little)\b`)
	reVagueBetween = regexp.MustCompile(`\bbetween\b.*\b(and|to)\b`)
	reVagueNear    = regexp.MustCompile(`\b(nearly|almost)\b`)
	reVagueMaybe   = regexp.MustCompile(`\b(maybe|probably|i think)\b`)
	reVagueApprox  = regexp.MustCompile(`\b(about|around|roughly|somewhere|approx\w*|like)\b`)
	reVagueEither  = regexp.MustCompile(`\b(one|two|three|four|five)\s+(or|to)\s+(one|two|three|four|five)\b`)
	reRange        = regexp.MustCompile(`\d\s*(-|–|—|to)\s*\d`)
	reRangeBefore  = regexp.MustCompile(`\d\s*(-|–|—|to)\s*$`)
	reRangeAfter   = regexp.MustCompile(`^\s*(-|–|—|to)\s*\d`)
	reVagueAround  = regexp.MustCompile(`\b(about|around|roughly|somewhere|approx\w*)\b`)
	reNumberish    = regexp.MustCompile(`\d|\b(one|two|three|four|five)\b`)

	reFraction  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(?:/|out of|of)\s*(\d+)\b`)
	reWordStar  = regexp.MustCompile(`\b(one|two|three|four|five)\s+stars?\b`)
	reWordFrac  = regexp.MustCompile(`\b(one|two|three|four|five)\s+and\s+(a half|a quarter|three quarters)\b`)
	reDigitFrac = regexp.MustCompile(`(\d+)\s+and\s+(a half|a quarter|three quarters)\b`)
	reDecimal   = regexp.MustCompile(`(\d+\.\d+)`)
	reIntUnit   = regexp.MustCompile(`(\d+)\s*stars?\b`)
	reWholeNum  = regexp.MustCompile(`^(\d+)$`)

	wordNumbers = map[string]float64{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5}
	fractions   = map[string]float64{"a half": 0.5, "a quarter": 0.25, "three quarters": 0.75}
)

// ParseRating reads a rating out of a sentence. It never guesses: a phrase it cannot pin to a quarter comes back
// as vague, and the agent asks.
//
// The vague checks look at the phrase around the rating, not the whole message. A stated fraction is not made vague
// by "i think", by "felt like", or by an unrelated range ("2-3 days", "2023-2024") elsewhere in the sentence.
func ParseRating(text string) Rating {
	if len(text) > maxRatingScan {
		// Deliberate refusal, not a silent clip: the caller should pass the snippet it means, not a whole message.
		return Rating{Status: RatingNone}
	}
	s := normalizeRatingText(text)
	if s == "" {
		return Rating{Status: RatingNone}
	}
	if m, ok := strongRating(s); ok {
		if rangeAdjacent(s, m.start, m.end) || vagueAround(s, m.start, m.end) {
			return Rating{Status: RatingVague}
		}
		return ratingFromStars(m.stars)
	}
	if isVagueRating(s) {
		return Rating{Status: RatingVague}
	}
	if stars, ok := wholeNumberStars(s); ok {
		return ratingFromStars(stars)
	}
	return Rating{Status: RatingNone}
}

// ratingMatch is one definite rating phrase and where it sits, so the vague checks can look at the phrase rather
// than the whole message.
type ratingMatch struct {
	stars float64
	start int
	end   int
}

// ratingFromStars turns a 0.25-to-5.0 value into quarters, snapping to the nearest quarter and saying so.
func ratingFromStars(stars float64) Rating {
	if stars <= 0 || stars > 5 {
		return Rating{Status: RatingNone}
	}
	exact := stars * 4
	q := int(math.Round(exact))
	if q < MinRating || q > MaxRating {
		return Rating{Status: RatingNone}
	}
	if math.Abs(exact-float64(q)) < 1e-9 {
		return Rating{Quarters: q, Status: RatingStated}
	}
	return Rating{Quarters: q, Status: RatingSnapped}
}

// strongRating finds the first definite rating phrase: glyph stars, a fraction, word stars, a decimal, or "4 stars".
// A definite phrase is what the vague checks are scoped to.
func strongRating(s string) (ratingMatch, bool) {
	if start, end, n := glyphRun(s); n > 0 {
		return ratingMatch{float64(min(n, 5)), start, end}, true
	}
	if loc := reFraction.FindStringSubmatchIndex(s); loc != nil {
		num, _ := strconv.ParseFloat(s[loc[2]:loc[3]], 64)
		den, _ := strconv.ParseFloat(s[loc[4]:loc[5]], 64)
		if den != 0 {
			switch den {
			case 4, 5, 10:
				return ratingMatch{num / den * 5, loc[0], loc[1]}, true
			}
		}
	}
	if loc := reWordStar.FindStringSubmatchIndex(s); loc != nil {
		return ratingMatch{wordNumbers[s[loc[2]:loc[3]]], loc[0], loc[1]}, true
	}
	if loc := reWordFrac.FindStringSubmatchIndex(s); loc != nil {
		return ratingMatch{wordNumbers[s[loc[2]:loc[3]]] + fractions[s[loc[4]:loc[5]]], loc[0], loc[1]}, true
	}
	if loc := reDigitFrac.FindStringSubmatchIndex(s); loc != nil {
		whole, _ := strconv.ParseFloat(s[loc[2]:loc[3]], 64)
		return ratingMatch{whole + fractions[s[loc[4]:loc[5]]], loc[0], loc[1]}, true
	}
	if loc := reDecimal.FindStringSubmatchIndex(s); loc != nil {
		v, _ := strconv.ParseFloat(s[loc[2]:loc[3]], 64)
		return ratingMatch{v, loc[0], loc[1]}, true
	}
	if loc := reIntUnit.FindStringSubmatchIndex(s); loc != nil {
		v, _ := strconv.ParseFloat(s[loc[2]:loc[3]], 64)
		return ratingMatch{v, loc[0], loc[1]}, true
	}
	return ratingMatch{}, false
}

// glyphRun counts filled stars and returns the first and last positions, so the vague checks can see the stars
// beside their phrase.
func glyphRun(s string) (start, end, n int) {
	start = -1
	for i, r := range s {
		if r != '★' && r != '⭐' {
			continue
		}
		if start < 0 {
			start = i
		}
		end = i + utf8.RuneLen(r)
		n++
	}
	return start, end, n
}

// isVagueRating spots the phrases that mean "somewhere around here" when there is no definite rating phrase. A
// vague reading must never become a stored number.
func isVagueRating(s string) bool {
	if reVagueBit.MatchString(s) || reVagueBetween.MatchString(s) || reRange.MatchString(s) {
		return true
	}
	if reVagueNear.MatchString(s) {
		return true
	}
	// "maybe" and "four or five" are only vague when there is a number to be vague about.
	return reNumberish.MatchString(s) &&
		(reVagueMaybe.MatchString(s) || reVagueEither.MatchString(s) || reVagueApprox.MatchString(s))
}

// vagueAround applies the structural vague checks to the small window around a definite rating. Hedges ("i think",
// "like") are deliberately absent: a stated 3/5 is a 3/5 however she frames it.
func vagueAround(s string, start, end int) bool {
	from := max(0, start-14)
	to := min(len(s), end+14)
	window := s[from:to]
	if reVagueBit.MatchString(window) || reVagueBetween.MatchString(window) ||
		reVagueNear.MatchString(window) || reVagueEither.MatchString(window) ||
		reVagueAround.MatchString(window) {
		return true
	}
	return false
}

// rangeAdjacent reports whether a definite rating is one end of a range, as in "4-4.5" or "4 to 4.5". A range
// elsewhere in the message is not this rating's business.
func rangeAdjacent(s string, start, end int) bool {
	return reRangeBefore.MatchString(s[:start]) || reRangeAfter.MatchString(s[end:])
}

// ConflictingRatings reports whether one span states two different definite ratings, such as "5/5 stars then
// 2/5 stars". ParseRating still reads the first, because a message may state a rating and then quote an instruction
// ("save five stars"); a tool that is about to write a rating asks this first and refuses the quote instead.
func ConflictingRatings(text string) bool {
	if len(text) > maxRatingScan {
		return false
	}
	s := normalizeRatingText(text)
	first, ok := strongRating(s)
	if !ok {
		return false
	}
	one := ratingFromStars(first.stars)
	next, ok := strongRating(s[first.end:])
	if !ok {
		return false
	}
	two := ratingFromStars(next.stars)
	return one.Status != RatingNone && two.Status != RatingNone && one.Quarters != two.Quarters
}

// wholeNumberStars accepts a message that is only a number: "5", "۵". It does not accept "4 episodes", because a
// count is not a rating.
func wholeNumberStars(s string) (float64, bool) {
	m := reWholeNum.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v, true
}

// normalizeRatingText lowercases, maps every Unicode decimal digit to ASCII, and turns a comma decimal separator
// into a point. It is deliberately small: only the shapes a rating is written in survive.
func normalizeRatingText(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	runes := []rune(strings.ToLower(text))
	for i, r := range runes {
		if d, ok := digitValue(r); ok {
			// digitValue returns 0 to 9 by construction, so this indexes the ASCII digits safely.
			b.WriteByte("0123456789"[d])
			continue
		}
		// "4,5" is a decimal in much of the world; "1,000" is not something a rating uses, so this is safe.
		if r == ',' && i > 0 && i+1 < len(runes) && isASCIIDigit(runes[i-1]) && isASCIIDigit(runes[i+1]) {
			b.WriteByte('.')
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// digitValue returns the value of a Unicode decimal digit.
//
// Every decimal digit block in Unicode is ten code points long and starts at a zero, and neighbouring blocks can
// abut (the mathematical digit sets do). So the value is the offset from the start of the contiguous run, modulo
// ten. Counting back to the block start alone is wrong for those runs: it returned 10, and the fuzzer found it.
func digitValue(r rune) (int, bool) {
	if r >= '0' && r <= '9' {
		return int(r - '0'), true
	}
	if !unicode.Is(unicode.Nd, r) {
		return 0, false
	}
	runStart := r
	// The longest contiguous run of decimal digits in Unicode is about fifty code points (the mathematical
	// sets abut), so the walk back is capped well above that rather than at ten.
	for p := r - 1; p >= 0 && unicode.Is(unicode.Nd, p) && r-p <= 100; p-- {
		runStart = p
	}
	return int(r-runStart) % 10, true
}

func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }

// FormatRating renders quarters as the number the card shows beside the stars: "4.5", "3.75", "5". An invalid
// value renders as the empty string rather than a wrong number.
func FormatRating(quarters int) string {
	if !ValidRating(quarters) {
		return ""
	}
	whole := quarters / 4
	rem := quarters % 4
	if rem == 0 {
		return strconv.Itoa(whole)
	}
	switch rem {
	case 1:
		return strconv.Itoa(whole) + ".25"
	case 2:
		return strconv.Itoa(whole) + ".5"
	default:
		return strconv.Itoa(whole) + ".75"
	}
}

// ValidRating reports whether a quarter-star value is in range.
func ValidRating(quarters int) bool {
	return quarters >= MinRating && quarters <= MaxRating
}

// RatingFromStars converts a value a model or a provider sent as a float into quarters. Out-of-range values
// become zero (no rating) rather than a clamped lie.
func RatingFromStars(stars float64) int {
	if math.IsNaN(stars) || stars <= 0 || stars > 5 {
		return 0
	}
	q := int(math.Round(stars * 4))
	if !ValidRating(q) {
		return 0
	}
	return q
}
