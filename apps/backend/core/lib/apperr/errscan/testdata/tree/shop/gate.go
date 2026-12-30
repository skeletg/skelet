package shop

import (
	"fmt"

	xerr "github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

type requirement struct{ Code, Message string }

// Codes that are computed, and what each call says about them
func owed(r requirement, kind xerr.Class, plugin requirement) error {
	if r.Code != "" {
		return xerr.New(r.Code, xerr.ClassValidation, r.Message) //apperr:codes SHOP_EMAIL_REQUIRED SHOP_PHONE_REQUIRED
	}
	if plugin.Code != "" {
		//apperr:codes * a plugin names its own
		return xerr.New(plugin.Code, kind, plugin.Message)
	}
	if kind != 0 {
		return xerr.New("SHOP_KIND", kind, "a class that is computed") //apperr:codes *
	}
	//apperr:codes not a code
	return xerr.New(r.Code, xerr.ClassConflict, r.Message)
}

func listed() error {
	return xerr.New("SHOP_LISTED", xerr.ClassConflict, "a literal code needs no list") //apperr:codes SHOP_LISTED
}

// An error's own text in a refusal's message
func said(err error, perr error, parseErr error, errMsg string) error {
	switch {
	case perr != nil:
		return xerr.Invalidf("quantity: %v", perr)
	case parseErr != nil:
		return xerr.New("SHOP_BAD_DATE", xerr.ClassValidation, "date: "+parseErr.Error())
	case errMsg != "":
		return xerr.Conflict(fmt.Sprintf("closed: %s (%v)", errMsg, ErrNotFound))
	case err == nil:
		return xerr.WrapClass(perr, xerr.ClassNotFound, "shop.said")
	}
	return xerr.NotFoundf("no shop: %v", err)
}

// None of these puts one there
func quiet(err error, errMsg string) error {
	switch {
	case errMsg == "quoted":
		return xerr.Invalidf("quantity: %s", xerr.Quote(err)) // a parse error of what the caller sent, let through on purpose
	case errMsg == "cause":
		return xerr.Invalid("quantity is not a number").Because(err)
	case errMsg == "fault":
		return xerr.Internalf("load shop: %v", err) // masked on the storefront
	case errMsg == "outage":
		return xerr.New("SHOP_DOWN", xerr.ClassUnavailable, "upstream: "+err.Error())
	case errMsg == "wrapped":
		return xerr.WrapClass(err, xerr.ClassInternal, "shop.quiet")
	}
	return xerr.Invalid(errMsg) // a string that happens to be named like one
}
