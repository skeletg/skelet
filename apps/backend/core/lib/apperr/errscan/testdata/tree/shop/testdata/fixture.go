package fixture

import "errors"

func fixture() error { return errors.New("a testdata directory below the root is not read") }
