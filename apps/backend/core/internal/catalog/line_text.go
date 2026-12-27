package catalog

import (
	"context"

	"github.com/google/uuid"
)

// ProductNamesBySKUs maps each SKU to its product's name in the locale, falling back to the default locale's - a SKU with no product, or no name in either language, is absent, so a caller keeps whatever it already had
func (s *core) ProductNamesBySKUs(ctx context.Context, skus []string, locale string) (map[string]string, error) {
	out := make(map[string]string, len(skus))
	if len(skus) == 0 {
		return out, nil
	}
	bySKU, err := s.repo.GetProductsBySKUs(ctx, skus)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(bySKU))
	for _, p := range bySKU {
		ids = append(ids, p.ID)
	}
	content, err := s.LoadProductsContent(ctx, ids, locale)
	if err != nil {
		return nil, err
	}
	for sku, p := range bySKU {
		if c, ok := content[p.ID]; ok && c.Name != "" {
			out[sku] = c.Name
		}
	}
	return out, nil
}

// OptionTextsByIDs maps option ids to their titles and value ids to theirs in the locale, with the fallback the option reads use - for a cart or order line that kept the ids of what was picked. An id with no content is absent
func (s *optionService) OptionTextsByIDs(ctx context.Context, optionIDs, valueIDs []uuid.UUID, locale string) (titles, labels map[uuid.UUID]string, err error) {
	titles, labels = map[uuid.UUID]string{}, map[uuid.UUID]string{}
	def := s.resolveDefaultLocale(ctx)
	if locale == "" {
		locale = def
	}
	if optionIDs = distinctIDs(optionIDs); len(optionIDs) > 0 {
		content, err := s.repo.ListProductOptionContentByOptionIDs(ctx, optionIDs)
		if err != nil {
			return nil, nil, err
		}
		for id, all := range content {
			if c, ok := pickLocalized(all, optionContentLocale, locale, def); ok && c.Title != "" {
				titles[id] = c.Title
			}
		}
	}
	if valueIDs = distinctIDs(valueIDs); len(valueIDs) > 0 {
		content, err := s.repo.ListProductOptionValueContentByValueIDs(ctx, valueIDs)
		if err != nil {
			return nil, nil, err
		}
		for id, all := range content {
			if c, ok := pickLocalized(all, valueContentLocale, locale, def); ok && c.Title != "" {
				labels[id] = c.Title
			}
		}
	}
	return titles, labels, nil
}
