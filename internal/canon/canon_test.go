package canon_test

import (
	"slices"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/canon"
)

func TestOrderBooksAcrossCanons(t *testing.T) {
	avail := []string{"gen", "tob", "1ma", "3ma", "jub", "mat", "xyz"}

	prot := canon.OrderBooks(canon.Protestant, avail)
	if !slices.Equal(prot.Ordered, []string{"gen", "mat"}) {
		t.Fatalf("protestant ordered = %v", prot.Ordered)
	}
	if !slices.Equal(prot.Additional, []string{"1ma", "3ma", "jub", "tob", "xyz"}) {
		t.Fatalf("protestant additional = %v", prot.Additional)
	}

	cath := canon.OrderBooks(canon.Catholic, avail)
	if !slices.Equal(cath.Ordered, []string{"gen", "tob", "1ma", "mat"}) {
		t.Fatalf("catholic ordered = %v", cath.Ordered)
	}

	east := canon.OrderBooks(canon.OrthodoxEastern, avail)
	if !slices.Equal(east.Ordered, []string{"gen", "tob", "1ma", "3ma", "mat"}) {
		t.Fatalf("orthodox-eastern ordered = %v", east.Ordered)
	}

	slav := canon.OrderBooks(canon.OrthodoxSlavonic, avail)
	if !slices.Equal(slav.Ordered, []string{"gen", "tob", "1ma", "3ma", "mat"}) {
		t.Fatalf("orthodox-slavonic ordered = %v", slav.Ordered)
	}

	eth := canon.OrderBooks(canon.OrthodoxEthiopian, avail)
	if !slices.Equal(eth.Ordered, []string{"gen", "jub", "tob", "1ma", "3ma", "mat"}) {
		t.Fatalf("orthodox-ethiopian ordered = %v", eth.Ordered)
	}

	if got := canon.BookName("jhn", "es"); got != "Juan" {
		t.Fatalf("BookName(jhn, es) = %q, want Juan", got)
	}
	if got := canon.BookName("jhn", "en"); got != "John" {
		t.Fatalf("BookName(jhn, en) = %q, want John", got)
	}
}
