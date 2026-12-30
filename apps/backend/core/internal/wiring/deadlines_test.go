package wiring

import (
	"testing"
	"time"

	"github.com/vektah/gqlparser/v2/ast"

	graphadmin "github.com/skeletg/skelet/apps/backend/core/graph/admin"
	graphfront "github.com/skeletg/skelet/apps/backend/core/graph/front"
)

func rootField(schema *ast.Schema, name string) bool {
	for _, root := range []*ast.Definition{schema.Query, schema.Mutation} {
		if root != nil && root.Fields.ForName(name) != nil {
			return true
		}
	}
	return false
}

// A field that is renamed or removed would keep its row here and lose its deadline in silence
func TestEveryFieldWithItsOwnDeadlineIsInItsSchema(t *testing.T) {
	for surface, tc := range map[string]struct {
		schema *ast.Schema
		fields map[string]time.Duration
	}{
		"admin":      {graphadmin.NewExecutableSchema(graphadmin.Config{}).Schema(), adminFieldDeadlines},
		"storefront": {graphfront.NewExecutableSchema(graphfront.Config{}).Schema(), frontFieldDeadlines},
	} {
		if len(tc.fields) == 0 {
			t.Errorf("%s: no field has a deadline of its own", surface)
		}
		for name := range tc.fields {
			if !rootField(tc.schema, name) {
				t.Errorf("%s: %q has a deadline of its own and is not a query or a mutation of the schema", surface, name)
			}
		}
	}
}

// A field's own deadline is there to give it longer than its surface does
func TestAFieldsOwnDeadlineIsLongerThanItsSurfaces(t *testing.T) {
	for name, d := range adminFieldDeadlines {
		if d <= DefaultAdminRequestTimeout {
			t.Errorf("admin %q: %v is not longer than the surface's %v", name, d, DefaultAdminRequestTimeout)
		}
	}
	for name, d := range frontFieldDeadlines {
		if d <= DefaultFrontRequestTimeout {
			t.Errorf("storefront %q: %v is not longer than the surface's %v", name, d, DefaultFrontRequestTimeout)
		}
	}
}

// Every checkout step goes through checkoutWrite, where a carrier is quoted - so a storefront mutation that sets something on the cart's checkout is one of them
func TestTheCheckoutStepsHaveTheCheckoutDeadline(t *testing.T) {
	schema := graphfront.NewExecutableSchema(graphfront.Config{}).Schema()
	for _, name := range []string{"placeOrder", "finalizeOrderPayment", "setCartDestination", "setCartShippingMethod", "setCartPaymentMethod"} {
		if schema.Mutation.Fields.ForName(name) == nil {
			t.Fatalf("%q is not a storefront mutation", name)
		}
		if frontFieldDeadlines[name] != checkoutFieldDeadline {
			t.Errorf("%q runs under %v, want checkout's %v", name, frontFieldDeadlines[name], checkoutFieldDeadline)
		}
	}
}

func TestARequestTimeoutIsReadInMilliseconds(t *testing.T) {
	for raw, want := range map[string]time.Duration{
		"":       20 * time.Second, // unset: the default
		"45000":  45 * time.Second,
		" 1500 ": 1500 * time.Millisecond,
		"0":      0, // off
		"-1":     20 * time.Second,
		"20s":    20 * time.Second, // not a number of milliseconds: the default, and a line in the log
	} {
		t.Setenv("FRONT_REQUEST_TIMEOUT_MS", raw)
		if got := EnvMillis("FRONT_REQUEST_TIMEOUT_MS", DefaultFrontRequestTimeout); got != want {
			t.Errorf("FRONT_REQUEST_TIMEOUT_MS=%q read as %v, want %v", raw, got, want)
		}
	}
}

func TestTheSurfacesDeadlinesComeFromTheEnvironment(t *testing.T) {
	t.Setenv("FRONT_REQUEST_TIMEOUT_MS", "")
	t.Setenv("ADMIN_REQUEST_TIMEOUT_MS", "")
	c, err := loadBase()
	if err != nil {
		t.Fatal(err)
	}
	if c.FrontRequestTimeout != 20*time.Second || c.AdminRequestTimeout != 60*time.Second {
		t.Errorf("defaults: storefront %v, admin %v, want 20s and 60s", c.FrontRequestTimeout, c.AdminRequestTimeout)
	}
	t.Setenv("FRONT_REQUEST_TIMEOUT_MS", "8000")
	t.Setenv("ADMIN_REQUEST_TIMEOUT_MS", "0")
	if c, err = loadBase(); err != nil {
		t.Fatal(err)
	}
	if c.FrontRequestTimeout != 8*time.Second || c.AdminRequestTimeout != 0 {
		t.Errorf("set: storefront %v, admin %v, want 8s and off", c.FrontRequestTimeout, c.AdminRequestTimeout)
	}
}
