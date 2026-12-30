package email

import (
	"errors"
	"net/textproto"
	"regexp"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Bounce classification for pure-SMTP deployments with no provider webhook - a permanent 5xx rejection at RCPT or DATA means the address is dead, so the send path can suppress it as a hard bounce
// A transient 4xx failure is retryable and must NOT suppress, and anything unclassifiable like a timeout or connection reset is treated as transient, since suppressing on an ambiguous network blip would wrongly block good addresses

var (
	basicCodeRe    = regexp.MustCompile(`\b([45])\d\d\b`)
	enhancedCodeRe = regexp.MustCompile(`\b([45])\.\d{1,3}\.\d{1,3}\b`)
)

// Inspects a Send error and reports whether it's a PERMANENT failure - matched is false when no SMTP code was found, and the caller should then treat it as transient
// What SMTPSender answers is read exactly, since it says which it was: ErrRejected is the relay refusing the address for good, and an outage of the relay is a verdict on the
// address only when the relay replied "try later" (4xx). A relay that could not be reached, or would not let this server in, said nothing about the recipient - and its
// error names a port, which the words below would read as a reply code (587).
// Any other sender's error is still read by its words
func ClassifyBounce(err error) (permanent, matched bool) {
	if err == nil {
		return false, false
	}
	if errors.Is(err, ErrRejected) {
		return true, true
	}
	if dep, down := apperr.DependencyOf(err); down && dep == apperr.DepMail {
		reply, replied := errors.AsType[*textproto.Error](err)
		return false, replied && reply.Code >= 400 && reply.Code < 500
	}
	msg := err.Error()
	if m := enhancedCodeRe.FindStringSubmatch(msg); m != nil {
		return m[1] == "5", true
	}
	if m := basicCodeRe.FindStringSubmatch(msg); m != nil {
		return m[1] == "5", true
	}
	lower := strings.ToLower(msg)
	for _, phrase := range []string{"user unknown", "no such user", "mailbox unavailable", "does not exist", "recipient rejected", "address rejected"} {
		if strings.Contains(lower, phrase) {
			return true, true
		}
	}
	return false, false
}
