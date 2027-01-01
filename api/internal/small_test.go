package internal_test

import (
	"testing"

	"kasa/api/internal/catalog"
	"kasa/api/internal/ledger"
	"kasa/api/internal/orders"
	"kasa/api/internal/tenancy"
)

func TestSlugify(t *testing.T) {
	for title, want := range map[string]string{
		"Джаз на даху":               "dzhaz-na-dakhu",
		"Зимовий вечір: квартет":     "zymovyy-vechir-kvartet",
		"  Rock & Roll 2026!  ":      "rock-roll-2026",
		"Об’єднання «Їжак» і Ґудзик": "obyednannya-yizhak-i-gudzyk",
		"../../etc/passwd":           "etc-passwd",
		"<script>alert(1)</script>":  "script-alert-1-script",
	} {
		if got := catalog.Slugify(title); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", title, got, want)
		}
	}
	if long := catalog.Slugify("дуже довга назва події що не має кінця і краю та ще трохи слів наостанок"); len(long) > 60 {
		t.Errorf("slug is %d characters long", len(long))
	}
	if short := catalog.Slugify("!!!"); len(short) < 2 {
		t.Errorf("a title without letters gave the slug %q", short)
	}
}

func TestIBAN(t *testing.T) {
	// The example from the National Bank's description of the format.
	if !tenancy.ValidIBAN("UA213223130000026007233566001") {
		t.Error("a correct IBAN was refused")
	}
	for _, bad := range []string{
		"UA213223130000026007233566002", // one digit off: the check digits catch it
		"UA21322313000002600723356600",  // too short
		"DE213223130000026007233566001", // another country
		"ua213223130000026007233566001",
		"",
	} {
		if tenancy.ValidIBAN(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestMoney(t *testing.T) {
	for kopecks, want := range map[int]string{
		0: "0 ₴", 5000: "50 ₴", 125050: "1\u00a0250,50 ₴", 100000000: "1\u00a0000\u00a0000 ₴", 99: "0,99 ₴", 105: "1,05 ₴",
	} {
		if got := ledger.Money(kopecks); got != want {
			t.Errorf("Money(%d) = %q, want %q", kopecks, got, want)
		}
	}
}

func TestFeeRoundsHalfUpAndNeverLosesAKopeck(t *testing.T) {
	for _, c := range []struct{ total, bps, want int }{
		{10000, 500, 500}, {9990, 500, 500}, {9989, 500, 499}, {1, 500, 0}, {10, 500, 1}, {0, 500, 0}, {123456, 0, 0}, {123456, 10000, 123456},
	} {
		if got := orders.Fee(c.total, c.bps); got != c.want {
			t.Errorf("Fee(%d, %d) = %d, want %d", c.total, c.bps, got, c.want)
		}
	}
}
