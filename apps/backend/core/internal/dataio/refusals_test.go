package dataio

import (
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What is wrong with an uploaded file is the uploader's to fix - the upload endpoint answers 400 for it and 500 only for a server fault, and tells the two apart by class
func TestAFileThatCannotBeReadAsRowsIsInput(t *testing.T) {
	codec, err := CodecFor(FormatCSV)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"an empty file":      "",
		"a duplicate column": "sku,name,sku\nA,B,C\n",
	} {
		_, err := codec.Reader(strings.NewReader(body))
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}

// A resource registered wrong is the code's mistake, found at boot
func TestAResourceRegisteredWrongIsAFault(t *testing.T) {
	if err := validate(Resource{}); apperr.ClassOf(err) != apperr.ClassInternal {
		t.Errorf("answered %s/%v (%v), want INTERNAL", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}

// A line of an uploaded JSONL file that is not JSON is the uploader's to fix, and says which line
func TestAJSONLLineThatIsNotJSONIsInput(t *testing.T) {
	codec, err := CodecFor(FormatJSONL)
	if err != nil {
		t.Fatal(err)
	}
	r, err := codec.Reader(strings.NewReader("{\"sku\":\"A\"}\n{\"sku\":\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Next(); err != nil {
		t.Fatalf("the first line is fine: %v", err)
	}
	_, err = r.Next()
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation || !strings.HasPrefix(err.Error(), "line 2: ") {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
