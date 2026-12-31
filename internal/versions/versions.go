// Package versions compares the numeric release versions used by Science and the manager.
package versions

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var releaseNumber = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){1,2}$`)

func Valid(v string) bool { return releaseNumber.MatchString(v) }

func Parts(v string) ([3]int, error) {
	var n [3]int
	if !Valid(v) {
		return n, errors.New("版本号格式无法识别")
	}
	for i, s := range strings.Split(v, ".") {
		n[i], _ = strconv.Atoi(s)
	}
	return n, nil
}
func Compare(a, b string) (int, error) {
	left, err := Parts(a)
	if err != nil {
		return 0, err
	}
	right, err := Parts(b)
	if err != nil {
		return 0, err
	}
	return slices.Compare(left[:], right[:]), nil
}
