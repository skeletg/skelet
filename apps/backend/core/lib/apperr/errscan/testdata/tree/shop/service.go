package shop

import (
	stderrors "errors"
	"fmt"

	"github.com/pkg/errors"

	"example.test/other"
	xerr "github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

type Service struct{}

func (s *Service) Open(name string) error {
	if name == "" {
		return stderrors.New("name is required")
	}
	if len(name) > 40 {
		return fmt.Errorf("name %q is too long", name)
	}
	if err := s.load(name); err != nil {
		return fmt.Errorf("load %s: %w", name, err)
	}
	return errors.New("github.com/pkg/errors is not the standard package")
}

func (s *Service) load(format string) error {
	return fmt.Errorf(format)
}

// A method called init is a method like any other
func (s *Service) init() error {
	return stderrors.New("a method named init")
}

func init() {
	_ = stderrors.New("built while the package loads")
}

var hooks = map[string]func() error{
	"close": func() error { return stderrors.New("inside a function literal at package level") },
}

func boot() error {
	if hooks == nil {
		return stderrors.New("no hooks") //apperr:unclassified boot only, never inside a request
	}
	//apperr:unclassified registration time
	return fmt.Errorf("no shop named %s", "x")
}

func trailing() error {
	if hooks == nil {
		return stderrors.New("spoken for") //apperr:unclassified this line only
	}
	return stderrors.New("the directive above trails its own line, so this one is not spoken for")
}

func stale() error {
	//apperr:unclassified nothing is built below this
	var err error
	//apperr:unclassified
	return fmt.Errorf("a directive with no reason: %d", 1)
}

func classified(cause error) error {
	if cause != nil {
		return xerr.New("SHOP_CLOSED", xerr.ClassConflict, "the shop is closed").Because(cause)
	}
	if hooks != nil {
		return &xerr.Error{Code: "SHOP_LITERAL", Class: xerr.ClassValidation, Message: "built as a literal"}
	}
	if hooks == nil {
		return &xerr.Error{Class: xerr.ClassInternal, Cause: cause}
	}
	xerr.RegisterSentinel(other.ErrElsewhere, "OTHER_ELSEWHERE", xerr.ClassNotFound)
	return xerr.Invalidf("%d is not a quantity", 0)
}

func coded(code string, class xerr.Class) error {
	return xerr.New(code, class, "a code that is not a literal")
}
