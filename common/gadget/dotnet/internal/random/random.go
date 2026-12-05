// Code for generating random data and helpers for common patterns for adding variableness to exploits.
package random

import (
	"crypto/rand"
	_ "embed"
	"math/big"
	"net"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
)

var (
	letters      = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	lowerLetters = []rune("abcdefghijklmnopqrstuvwxyz")
	upperLetters = []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	hex          = []rune("0123456789abcdef")
	digits       = []rune("0123456789")
)

// RandIntRange generates an `int` between [min,max). When the interval is empty
// (max <= min) there is no value to pick, so rangeMin is returned rather than
// letting crypto/rand.Int panic on a non-positive argument.
func RandIntRange(rangeMin int, rangeMax int) int {
	if rangeMax <= rangeMin {
		return rangeMin
	}
	rangeMaxBig := big.NewInt(int64(rangeMax) - int64(rangeMin))
	n, err := rand.Int(rand.Reader, rangeMaxBig)
	if err != nil {
		// if random fails the process will die anyway: https://github.com/golang/go/issues/66821
		output.PrintfFrameworkError("Random generation error: %s", err.Error())

		return 0
	}

	return int(n.Int64() + int64(rangeMin))
}

// RandPositiveInt generates a non-negative crypto-random number in the half-open interval [0,max).
// An empty interval (max <= 0) has no value to pick, so 0 is returned rather than letting
// crypto/rand.Int panic on a non-positive argument.
func RandPositiveInt(rangeMax int) int {
	if rangeMax <= 0 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(rangeMax)))
	if err != nil {
		// if random fails the process will die anyway: https://github.com/golang/go/issues/66821
		output.PrintfFrameworkError("Random generation error: %s", err.Error())

		return 0
	}

	return int(n.Int64())
}

// RandLetters generates a random alpha string of length n.
func RandLetters(n int) string {
	runeSlice := make([]rune, n)
	for i := range runeSlice {
		runeSlice[i] = letters[RandPositiveInt(len(letters))]
	}

	return string(runeSlice)
}

// RandLettersNoBadChars generates a random alpha string with no bad chars of length n.
// This will return an empty string if the caller badchars all "letters".
func RandLettersNoBadChars(n int, badchars []rune) string {
	// rebuild the letters slice without the bad chars. O(n^2) implementation
	// not really sure it is worthwhile to get more fancy :shrug:
	var nobad []rune
	for _, letter := range letters {
		found := false
		for _, char := range badchars {
			if char == letter {
				found = true
			}
		}
		if !found {
			nobad = append(nobad, letter)
		}
	}

	if len(nobad) == 0 {
		return ""
	}

	runeSlice := make([]rune, n)
	for i := range runeSlice {
		runeSlice[i] = nobad[RandPositiveInt(len(nobad))]
	}

	return string(runeSlice)
}

// RandLettersRange generates a random alpha string of length [min,max).
func RandLettersRange(rangeMin int, rangeMax int) string {
	return RandLetters(RandIntRange(rangeMin, rangeMax-1))
}

// RandMAC generates a random MAC address and returns it.
func RandMAC() string {
	parts := []string{}
	for range 6 {
		parts = append(parts, RandHex(2))
	}

	return strings.Join(parts, ":")
}

// Generate a string of random hex characters of length n.
func RandHex(n int) string {
	runeSlice := make([]rune, n)
	for i := range runeSlice {
		runeSlice[i] = hex[RandPositiveInt(len(hex))]
	}

	return string(runeSlice)
}

// RandHexRange generates a random hex string of length [min,max).
func RandHexRange(rangeMin int, rangeMax int) string {
	return RandHex(RandIntRange(rangeMin, rangeMax-1))
}

// Generate a string of random digits.
func RandDigits(n int) string {
	runeSlice := make([]rune, n)
	for i := range runeSlice {
		runeSlice[i] = digits[RandPositiveInt(len(digits))]
	}

	// keep assigning a new digit until the first one isn't 0'
	if len(runeSlice) > 0 {
		for runeSlice[0] == '0' {
			runeSlice[0] = digits[RandPositiveInt(len(digits))]
		}
	}

	return string(runeSlice)
}

// RandDigitsRange generates a random numeric string of length [min,max).
func RandDigitsRange(rangeMin int, rangeMax int) string {
	return RandDigits(RandIntRange(rangeMin, rangeMax))
}

// RandDomain generates a random domain name with a common TLDs. The domain will be between 8 and 14 characters.
func RandDomain() string {
	return strings.ToLower(RandLettersRange(4, 10) + "." + CommonTLDs[RandPositiveInt(len(CommonTLDs))])
}

// RandEmail generates a random email address using common domain TLDs. The largest size of the
// generated domain will be 23 characters and smallest will be 13 characters. The goal is not to
// generate a set of RFC valid domains, but simple lower case emails that are valid for most
// automated account registration or usage, so these might be "too simple" or for some uses.
func RandEmail() string {
	return strings.ToLower(RandLettersRange(4, 8) + "@" + RandDomain())
}

// CommonTLDs contains the 3 most common DNS TLDs.
var CommonTLDs = []string{
	"com",
	"org",
	"net",
}

// RandIPv4 generates a random IPv4 address.
func RandIPv4() net.IP {
	return net.IPv4(
		byte(RandIntRange(1, 256)),
		byte(RandIntRange(1, 256)),
		byte(RandIntRange(1, 256)),
		byte(RandIntRange(1, 256)),
	)
}

// RandIPv4Private Generates a random private IPv4 address.
func RandIPv4Private() net.IP {
	n, _ := rand.Int(rand.Reader, big.NewInt(3))
	switch n.Int64() {
	case 0:
		return net.IPv4(
			10,
			byte(RandIntRange(1, 256)),
			byte(RandIntRange(1, 256)),
			byte(RandIntRange(1, 256)),
		)
	case 1:
		return net.IPv4(
			172,
			byte(RandIntRange(16, 32)),
			byte(RandIntRange(1, 256)),
			byte(RandIntRange(1, 256)),
		)
	default:
		return net.IPv4(
			192,
			168,
			byte(RandIntRange(1, 256)),
			byte(RandIntRange(1, 256)),
		)
	}
}

// RandomIPv4Loopback generates IPv4 Loopback address.
func RandIPv4Loopback() net.IP {
	return net.IPv4(
		127,
		byte(RandIntRange(1, 256)),
		byte(RandIntRange(1, 256)),
		byte(RandIntRange(1, 256)),
	)
}

// RandIPv6 generates a random IPv6 address.
func RandIPv6() net.IP {
	ip := make(net.IP, net.IPv6len)
	for i := range net.IPv6len {
		ip[i] = byte(RandIntRange(1, 256))
	}

	return ip
}

//go:embed zoneinfo_names.txt
var zoneinfoNames string

// timezoneNames holds the canonical IANA zone names, split once from the embedded
// zoneinfo_names.txt (generated from the Go toolchain's own tz database).
var timezoneNames = strings.Split(strings.TrimSpace(zoneinfoNames), "\n")

//go:generate go run gen_zoneinfo.go

// RandTimezone returns a random IANA timezone name such as "Europe/Paris". It is meant
// as realistic filler for a timezone field an exploit has to send but whose value does
// not change the outcome, so the value is not a fixed tell on the wire. The names are
// embedded at build time from the same tz database the standard library ships, so it
// works on any host with no dependency on a local zoneinfo tree.
func RandTimezone() string {
	return timezoneNames[RandPositiveInt(len(timezoneNames))]
}

// DefaultPasswordLength is the length Password uses when PasswordOpts.Length is less than 1.
const DefaultPasswordLength = 12

const (
	// SpecialChars is the class of special characters Password uses by default. It holds the
	// ASCII punctuation without the quotes, the backslash and the space, so the result can be
	// placed in a quoted string. The '-' is last so the class can be used in AllowedChars.
	SpecialChars = "!#$%&()*+,./:;<=>?@[]^_{|}~-"
	// QuoteChars is the class of quote characters. Password does not use it by default, add it
	// to AllowedChars for a policy that accepts them.
	QuoteChars = "\"'`"
)

// PasswordOpts configures Password. It is useful when an exploit has to invent a password
// that satisfies a target's policy, for example while automating a password reset or a new
// account registration.
type PasswordOpts struct {
	// Length is the number of characters to generate. A value less than 1 uses DefaultPasswordLength.
	Length int
	// AllowedChars is the pool of characters to draw from. Inclusive ranges are expanded, so
	// "0-9a-z!#" yields the digits, the lowercase letters, '!' and '#'. Write a literal '-' at
	// the start or end of the string. When empty, the pool is the lowercase letters, the uppercase
	// letters, the digits and SpecialChars, and the result holds at least one character of each
	// of these classes (when one survives BadChars and Length leaves room for it).
	AllowedChars string
	// BadChars lists characters to drop from the pool, for forms that reject them.
	BadChars string
	// Upper adds the uppercase letters to the pool of AllowedChars and guarantees at least one
	// of them in the result (when one survives BadChars), for policies that require an uppercase
	// character. The default pool already does this.
	Upper bool
}

// Password generates a random password from opts. It returns an empty string when the options
// leave no usable characters, for example when every allowed character is also a bad character.
func Password(opts PasswordOpts) string {
	length := opts.Length
	if length < 1 {
		length = DefaultPasswordLength
	}

	// required lists the classes that must each appear once in the result.
	var pool, required [][]rune
	if opts.AllowedChars == "" {
		required = [][]rune{lowerLetters, upperLetters, digits, []rune(SpecialChars)}
	} else {
		pool = append(pool, expandCharRanges(opts.AllowedChars))
		if opts.Upper {
			required = [][]rune{upperLetters}
		}
	}
	pool = append(pool, required...)

	bad := make(map[rune]bool, len(opts.BadChars))
	for _, r := range opts.BadChars {
		bad[r] = true
	}
	usable := dedupeWithout(slices.Concat(pool...), bad)
	if len(usable) == 0 {
		return ""
	}

	out := make([]rune, 0, length)
	for _, class := range required {
		members := dedupeWithout(class, bad)
		if len(members) == 0 || len(out) == length {
			continue
		}
		out = append(out, members[RandPositiveInt(len(members))])
	}
	for len(out) < length {
		out = append(out, usable[RandPositiveInt(len(usable))])
	}
	// the required characters were placed first, move them to random positions
	for i := len(out) - 1; i > 0; i-- {
		j := RandPositiveInt(i + 1)
		out[i], out[j] = out[j], out[i]
	}

	return string(out)
}

// expandCharRanges turns a character specification into its rune set, expanding inclusive
// ranges such as "0-9" or "a-z". A '-' with no character on one side is taken literally.
func expandCharRanges(spec string) []rune {
	runes := []rune(spec)

	var out []rune
	i := 0
	for i < len(runes) {
		if i+2 < len(runes) && runes[i+1] == '-' && runes[i] <= runes[i+2] {
			for c := runes[i]; c <= runes[i+2]; c++ {
				out = append(out, c)
			}
			i += 3

			continue
		}
		out = append(out, runes[i])
		i++
	}

	return out
}

// dedupeWithout returns the runes of in with duplicates and any rune present in bad removed,
// preserving order.
func dedupeWithout(in []rune, bad map[rune]bool) []rune {
	seen := make(map[rune]bool, len(in))

	var out []rune
	for _, r := range in {
		if bad[r] || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}

	return out
}
