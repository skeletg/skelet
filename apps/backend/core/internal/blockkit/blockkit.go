// Package blockkit is the shared CMS page-layout engine - the typed block tree a page's body stores, its validation, and safe HTML rendering.
// SYNC SENTINEL: the block `type` strings are a contract with the dashboard palette and the storefront renderer, and skelet check contracts fails the build when they drift
package blockkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

var ErrInvalidDocument = errors.New("invalid block document")

const maxDepth = 8 // containers land in a later phase and v1 is flat, but the bound means a malformed or cyclic tree can't blow the stack

type Block struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Props  map[string]any `json:"props,omitempty"`
	Blocks []Block        `json:"blocks,omitempty"`
}

type Document struct { // what cms_page_content.body holds for a block-built page - a body that doesn't parse to one with blocks is freeform content, which the storefront falls back to plain text for
	Version int     `json:"version"`
	Blocks  []Block `json:"blocks"`
}

const ( // built-in block types for v1 - the dynamic ones (product, collection, category, blog) carry a source descriptor in Props and the storefront fetches their data
	TypeHero           = "hero"
	TypeRichText       = "rich_text"
	TypeProductGrid    = "product_grid"
	TypeCollectionGrid = "collection_grid"
	TypeCategoryGrid   = "category_grid"
	TypeBlogGrid       = "blog_grid"
	TypeCTABanner      = "cta_banner"
	TypeHTML           = "html"
	TypeRef            = "ref"
	TypeSection        = "section"
	TypeColumns        = "columns"
	TypeAccordion      = "accordion"
	TypeTabs           = "tabs"
	TypeVideo          = "video"
	TypeGallery        = "gallery"
	TypeDivider        = "divider"
	TypeQuote          = "quote"
	TypeStats          = "stats"
	TypeCallout        = "callout"
	TypeButtons        = "buttons"
	TypeMediaText      = "media_text"
	TypeFeatureGrid    = "feature_grid"
	TypeLogos          = "logos"
	TypeTimeline       = "timeline"
	TypeValueStrip     = "value_strip"
	TypePromoMosaic    = "promo_mosaic"
	TypeForm           = "form"            // embeds a custom web form by id, resolved and inlined server-side
	TypeCompanyReviews = "company_reviews" // the channel's company rating, and its reviews when set to list them - the storefront reads both itself
)

var BuiltinTypes = map[string]bool{
	TypeHero: true, TypeRichText: true, TypeProductGrid: true,
	TypeCollectionGrid: true, TypeCategoryGrid: true, TypeBlogGrid: true,
	TypeCTABanner: true, TypeHTML: true, TypeRef: true,
	TypeSection: true, TypeColumns: true,
	TypeAccordion: true, TypeTabs: true, TypeVideo: true, TypeGallery: true, TypeDivider: true,
	TypeQuote: true, TypeStats: true, TypeCallout: true, TypeButtons: true,
	TypeMediaText: true, TypeFeatureGrid: true, TypeLogos: true, TypeTimeline: true,
	TypeForm:       true,
	TypeValueStrip: true, TypePromoMosaic: true,
	TypeCompanyReviews: true,
}

type CustomTypeChecker func(typeKey string) bool // reports whether a type string is an admin-defined custom block for the channel - a nil checker means no custom types

func CloneWithNewIDs(doc Document) Document { // regenerating every block ID lets a page-type template seed a new page without two pages sharing IDs - Props carry by reference, since they're value data serialized into the new body immediately after and the template is never mutated
	return Document{Version: doc.Version, Blocks: cloneBlocks(doc.Blocks)}
}

func cloneBlocks(in []Block) []Block {
	if in == nil {
		return nil
	}
	out := make([]Block, len(in))
	for i, b := range in {
		out[i] = Block{
			ID:     uuid.NewString(),
			Type:   b.Type,
			Props:  b.Props,
			Blocks: cloneBlocks(b.Blocks),
		}
	}
	return out
}

func ParseDocument(raw json.RawMessage) (doc Document, ok bool) {
	if len(raw) == 0 {
		return Document{}, false
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Document{}, false
	}
	return doc, doc.Blocks != nil || doc.Version > 0 // a block document is identified by a blocks array or an explicit version - plain rich-text and Lexical bodies are objects with neither
}

// Outline is a body's blocks by type, in order, with a container opened onto what it holds - enough to show how a page is built without its content. It reads a body that is already decoded, so a caller that decoded it to serve it doesn't parse it twice. Nil for a body that isn't block-built
func Outline(body any) []string {
	doc, ok := body.(map[string]any)
	if !ok {
		return nil
	}
	blocks, ok := doc["blocks"].([]any)
	if !ok {
		return nil
	}
	var out []string
	var walk func(blocks []any, depth int)
	walk = func(blocks []any, depth int) {
		for _, raw := range blocks {
			b, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if inner, _ := b["blocks"].([]any); len(inner) > 0 && depth < maxDepth {
				walk(inner, depth+1)
				continue
			}
			if t, _ := b["type"].(string); t != "" {
				out = append(out, t)
			}
		}
	}
	walk(blocks, 0)
	return out
}

// A JSON object carrying a blocks key is claiming to be a Document, so it must parse as one or be refused - never stored or served as freeform
func ClaimsDocument(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &keys); err != nil {
		return false
	}
	_, ok := keys["blocks"]
	return ok
}

func CheckBody(raw json.RawMessage, custom CustomTypeChecker) error {
	doc, ok := ParseDocument(raw)
	if !ok {
		if ClaimsDocument(raw) {
			return fmt.Errorf("%w: body does not parse", ErrInvalidDocument)
		}
		return nil
	}
	return Validate(doc, custom)
}

func Validate(doc Document, custom CustomTypeChecker) error { // every block needs a known type, built-in or a channel custom one, nesting within maxDepth, and an id unique in the page - the storefront keys blocks by id and the editor selects by it
	if err := validateBlocks(doc.Blocks, custom, 1, map[string]bool{}); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	return nil
}

func validateBlocks(blocks []Block, custom CustomTypeChecker, depth int, ids map[string]bool) error {
	if depth > maxDepth {
		return apperr.Invalidf("block nesting exceeds %d levels", maxDepth)
	}
	for i, b := range blocks {
		if b.Type == "" {
			return apperr.Invalidf("block %d has no type", i)
		}
		if b.ID == "" {
			return apperr.Invalidf("block %d (%s) has no id", i, b.Type)
		}
		if ids[b.ID] {
			return apperr.Invalidf("block id %q is used twice", b.ID)
		}
		ids[b.ID] = true
		if !BuiltinTypes[b.Type] && (custom == nil || !custom(b.Type)) {
			return apperr.Invalidf("unknown block type %q", b.Type)
		}
		if b.Type == TypeRef {
			if _, ok := b.Props["slug"].(string); !ok {
				return apperr.Invalidf("ref block %d missing slug", i)
			}
		}
		if len(b.Blocks) > 0 {
			if err := validateBlocks(b.Blocks, custom, depth+1, ids); err != nil {
				return err
			}
		}
	}
	return nil
}
