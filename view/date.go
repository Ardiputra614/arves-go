package view

import (
	"strconv"
	"time"
)

var monthsID = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
var shortID = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

// Date writes a date such as "22 Des 2026", or "22 Desember 2026" when long.
// lang is "id" or "en". The zone of t is used as it is; the view helpers
// date, datetime and date_long use APP_TIMEZONE and APP_LANG.
func Date(t time.Time, lang string, long bool) string {
	m := t.Month().String()
	switch {
	case lang == "id" && long:
		m = monthsID[t.Month()-1]
	case lang == "id":
		m = shortID[t.Month()-1]
	case !long:
		m = m[:3]
	}
	return strconv.Itoa(t.Day()) + " " + m + " " + strconv.Itoa(t.Year())
}
