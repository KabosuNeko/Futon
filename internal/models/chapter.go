package models

type Chapter struct {
	ID     string
	Number string
	Title  string
	// Volume is only set when another chapter has the same Number.
	Volume string
}
