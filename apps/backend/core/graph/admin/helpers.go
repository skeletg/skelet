package admin

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/graph/modelconv"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// The id came from the request, so one that does not parse is the caller's: INVALID_ID, with the resolver's line as its origin. It used to wrap the parser's error with no class, and every one of the 440 resolvers that call this answered a mistyped id as a server fault.
// The parser's sentence is safe to quote - it describes the format of what was sent and nothing else
func parseID(id, entity string) (uuid.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return uuid.UUID{}, apperr.New("INVALID_ID", apperr.ClassValidation, fmt.Sprintf("invalid %s id: %s", entity, apperr.Quote(err))).At(1)
	}
	return u, nil
}

func parseOptionalUUID(s *string) *uuid.UUID {
	if s == nil {
		return nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil // gqlgen validates scalar types before resolvers, so a bad uuid shouldn't get this far
	}
	return &id
}

func metadataInputToStringMap(items []*model.MetadataInput) map[string]string { // nil and empty input both yield an empty, non-nil map
	out := make(map[string]string, len(items))
	for _, it := range items {
		if it == nil {
			continue
		}
		out[it.Key] = it.Value
	}
	return out
}

func jsonRawFromAny(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil // nil stays nil so callers can tell "no default" from "default = null"
	}
	return json.Marshal(v)
}

func marshalJSON(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func boolOrDefault(p *bool, d bool) bool {
	if p == nil {
		return d
	}
	return *p
}

func stringOr(p *string, d string) string {
	if p == nil {
		return d
	}
	return *p
}

func int32Or(p *int32, d int32) int32 {
	if p == nil {
		return d
	}
	return *p
}

// nil stays nil, so a domain input can tell an absent number from an explicit zero
func int16Ptr(p *int32) *int16 {
	if p == nil {
		return nil
	}
	v := int16(*p)
	return &v
}

func float64Or(p *float64, d float64) float64 {
	if p == nil {
		return d
	}
	return *p
}

// Shared converters live in graph/modelconv - these aliases keep existing call sites unchanged
var (
	toAddressInput            = modelconv.AddressInput
	toAddressModel            = modelconv.AddressModel
	toCategoryContentModel    = modelconv.CategoryContentModel
	toCollectionContentModels = modelconv.CollectionContentModels
	toCollectionCoverModel    = modelconv.CollectionCoverModel
	toConfigScopeModel        = modelconv.ConfigScopeModel
	toCurrencyModel           = modelconv.CurrencyModel
	toCustomerConsentModel    = modelconv.CustomerConsentModel
	toCustomerGroupModel      = modelconv.CustomerGroupModel
	toLocaleModel             = modelconv.LocaleModel
	toMetadataItems           = modelconv.MetadataItems
	toOrderAddressModel       = modelconv.OrderAddressModel
	toOrderEventModel         = modelconv.OrderEventModel
	toOrderLineModel          = modelconv.OrderLineModel
	toLinePriceSource         = modelconv.LinePriceSource
	toProductContentModels    = modelconv.ProductContentModels
	toProductMediaModel       = modelconv.ProductMediaModel
	toStringMapItems          = modelconv.StringMapItems
	attributeInputTypeToGQL   = modelconv.AttributeInputTypeToGQL
	referenceTargetToGQL      = modelconv.ReferenceTargetToGQL
	referenceTargetFromGQL    = modelconv.ReferenceTargetFromGQL
	boolOrFalse               = modelconv.BoolOrFalse
	customerMetadataItems     = modelconv.CustomerMetadataItems
	resolveMediaRole          = modelconv.ResolveMediaRole
	effectiveTracksInventory  = modelconv.EffectiveTracksInventory
	toGroupedMemberModels     = modelconv.GroupedMemberModels
	productVariantModeModel   = modelconv.ProductVariantModeModel

	toBlogAuthorModel   = modelconv.BlogAuthorModel
	toBlogCategoryModel = modelconv.BlogCategoryModel
	blogCategoryModels  = modelconv.BlogCategoryModels
	toBlogTagModel      = modelconv.BlogTagModel
	toBlogPostModel     = modelconv.BlogPostModel

	toCMSRelationshipTarget     = modelconv.CMSRelationshipTarget
	cmsMetadataItems            = modelconv.CMSMetadataItems
	toCMSPageContentModel       = modelconv.CMSPageContentModel
	toCMSPageContentModels      = modelconv.CMSPageContentModels
	toCMSPageSelectionsModel    = modelconv.CMSPageSelectionsModel
	toCMSPageRelationshipsModel = modelconv.CMSPageRelationshipsModel
)
