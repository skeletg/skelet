// The library's own files call its constructor with no qualifier, and name a class the same way
package apperr

var slow = map[string]*Error{
	"db": New("OWN_SLOW", ClassUnavailable, "it took too long"),
}

// A New that is somebody else's is not read: only the bare call counts, and only here
func other() error { return shop.New("OWN_NOT_OURS", ClassUnavailable, "elsewhere") }
