package front

import (
	"context"

	"github.com/google/uuid"
	model1 "github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/dataloaders"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/media"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
)

// Per-question validation and answer/media bookkeeping are the service's - this only settles which product, on which channel, and that the channel sells it
func (r *mutationResolver) SubmitProductReview(ctx context.Context, input model.SubmitReviewInput) (*model1.Review, error) {
	if err := r.checkRate(ctx, "review_submit"); err != nil {
		return nil, err
	}
	productID, err := uuid.Parse(input.ProductID)
	if err != nil {
		return nil, invalidID("product")
	}
	storeID := channelIDFromContext(ctx) // answers validate against the product_type's curated question set, and going through the catalog service gets store visibility enforced on the way
	if storeID == nil {
		return nil, storeRequired()
	}
	prod, err := r.CatalogSvc.GetProductHeaderForChannel(ctx, productID, *storeID, r.activeLocale(ctx))
	if err != nil {
		return nil, err
	}
	return r.submitReview(ctx, *storeID, productID, prod.ProductTypeID, reviewSubmission{
		Title: input.Title, Body: input.Body, Answers: input.Answers, MediaAssetIDs: input.MediaAssetIds,
		GuestName: input.GuestName, GuestEmail: input.GuestEmail,
	})
}

// Signs a PUT the browser writes to directly with the declared Content-Type, and the returned assetId then rides the submit mutation's mediaAssetIds
// The file is signed into the private store, where it has no address: submitProductReview reads it, and publishes it only if it is the picture or video it was declared as
// The auth gate mirrors the submission gate - customers always pass, guests only when the policy allows guest submissions, and everything else gets the standard "unauthenticated" error the storefront already handles
func (r *mutationResolver) RequestReviewMediaUpload(ctx context.Context, productID string, filename string, mimeType string, sizeBytes int32) (*model.ReviewMediaUpload, error) {
	if err := r.checkRate(ctx, "review_media_upload"); err != nil {
		return nil, err
	}
	if err := r.checkUploadBudget(ctx, uploadReviewMedia); err != nil {
		return nil, err
	}
	if channel.OptionalCustomerID(ctx) == nil {
		policy := r.ReviewSvc.ReadPolicy(ctx)
		if policy.RequireAuthentication {
			if _, err := channel.RequireCustomerForCurrentStore(ctx); err != nil {
				return nil, err
			}
		}
	}
	storeID := channelIDFromContext(ctx)
	if storeID == nil {
		return nil, storeRequired()
	}
	// productID has to clear the catalog BEFORE presigning or a hostile caller poisons the media library with arbitrary subdirectories like reviews/foo/ or reviews/../../ - uuid.Parse kills non-UUIDs, and the channel lookup kills unknown products and ones this channel doesn't sell, which the submission would refuse anyway
	pid, err := uuid.Parse(productID)
	if err != nil {
		return nil, invalidID("product")
	}
	if _, err := r.CatalogSvc.GetProductHeaderForChannel(ctx, pid, *storeID, r.activeLocale(ctx)); err != nil {
		return nil, err
	}
	// reviews/<productId>/<filename> keeps the tree one level deep, scales into thousands of products and lets admins bulk-clean a retired product's review media - scoping by reviewId is impossible because submitProductReview only creates the row after the upload
	res, err := r.MediaLibrarySvc.RequestStagedUpload(ctx, medialibrary.StagedUploadInput{
		Dir:       "reviews/" + pid.String(),
		Filename:  filename,
		MimeType:  mimeType,
		SizeBytes: int64(sizeBytes),
		Types:     media.ReviewMediaTypes, // a review carries pictures and video - the library also takes PDFs, which a review has no use for
	})
	if err != nil {
		return nil, err
	}
	return &model.ReviewMediaUpload{
		AssetID:   res.Asset.ID.String(),
		UploadURL: res.UploadURL,
		ExpiresAt: res.ExpiresAt,
	}, nil
}

// Voter identity is the authenticated customer first, then the storefront's X-Review-Voter-Token cookie - the anon path only opens when reviews/votes/require_authentication is off, and same browser → same token → same row, so button-mashing on refresh still counts once
// value: 1 = helpful, -1 = not helpful, 0 = clear the caller's vote
func (r *mutationResolver) VoteReview(ctx context.Context, reviewID string, value int32) (*model1.Review, error) {
	if err := r.checkRate(ctx, "review_vote"); err != nil {
		return nil, err
	}
	rid, err := uuid.Parse(reviewID)
	if err != nil {
		return nil, invalidID("review")
	}
	voter, err := r.voterFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := r.ReviewSvc.VoteReview(ctx, voter, rid, int16(value)); err != nil {
		return nil, err
	}
	rev, err := r.ReviewSvc.GetPublishedReview(ctx, rid) // the vote already refused a review this channel doesn't show - reading it back the same way keeps one from leaking if it stops being shown in between
	if err != nil {
		return nil, err
	}
	return r.hydrateReviewModel(ctx, rev)
}

func (r *productResolver) ReviewQuestions(ctx context.Context, obj *model1.Product) ([]*model1.ReviewQuestion, error) {
	// each question comes back with its Content slot filled, so the Label/HelpText field resolvers never need a follow-up call
	ptID, err := r.productTypeIDOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	locale := r.activeLocale(ctx)
	questions, err := r.getAssignedQuestionsLocalized(ctx, ptID, locale)
	if err != nil {
		return nil, err
	}
	out := make([]*model1.ReviewQuestion, len(questions))
	for i, q := range questions {
		out[i] = reviewQuestionToModel(q)
	}
	return out, nil
}

func (r *productResolver) Reviews(ctx context.Context, obj *model1.Product, limit *int32, offset *int32, sort *model.ReviewSort, withMediaOnly *bool) ([]*model1.Review, error) {
	// approved reviews only - the order and the media filter are the query's, so they hold across pages
	productID, err := productIDFromObj(obj)
	if err != nil {
		return nil, err
	}
	opts := reviewListOptions(limit, offset, sort, withMediaOnly)
	var rows []review.Review // the loader batches across siblings like a configurable's children, the service call covers unmounted paths, and both hand back the same page
	if loaders := dataloaders.For(ctx); loaders != nil {
		rows, err = loaders.ProductReviews.Load(ctx, dataloaders.ReviewsKey{ProductID: productID, Limit: opts.Limit, Offset: opts.Offset, Sort: opts.Sort, MediaOnly: opts.MediaOnly})()
	} else {
		rows, _, err = r.ReviewSvc.ListReviewsForProduct(ctx, productID, opts)
	}
	if err != nil {
		return nil, err
	}
	return r.reviewModels(ctx, obj, rows)
}

func (r *productResolver) ReviewPage(ctx context.Context, obj *model1.Product, limit *int32, offset *int32, sort *model.ReviewSort, withMediaOnly *bool) (*model.ReviewPage, error) {
	productID, err := productIDFromObj(obj)
	if err != nil {
		return nil, err
	}
	rows, total, err := r.ReviewSvc.ListReviewsForProduct(ctx, productID, reviewListOptions(limit, offset, sort, withMediaOnly))
	if err != nil {
		return nil, err
	}
	items, err := r.reviewModels(ctx, obj, rows)
	if err != nil {
		return nil, err
	}
	return &model.ReviewPage{Items: items, Total: int32(total)}, nil
}

func (r *productResolver) ReviewAggregates(ctx context.Context, obj *model1.Product) (*model.ReviewAggregates, error) {
	productID, err := productIDFromObj(obj)
	if err != nil {
		return nil, err
	}
	agg, err := r.cachedAggregates(ctx, productID)
	if err != nil {
		return nil, err
	}
	out := r.aggregatesToModel(ctx, agg)
	if selectsField(ctx, "perQuestion") { // per-question averages need the question models for their labels - a star row never asks, so it skips both
		ptID, err := r.productTypeIDOf(ctx, obj)
		perQuestion, aerr := r.perQuestionAggregates(ctx, productID)
		if err == nil && aerr == nil {
			if questions, qerr := r.getAssignedQuestionsLocalized(ctx, ptID, r.activeLocale(ctx)); qerr == nil {
				out.PerQuestion = perQuestionToModel(perQuestion, questions)
			}
		}
	}
	return out, nil
}

// Reads the cached AI "what customers say" summary in the request's language - no AI call at render time, and any error yields null rather than breaking the PDP
func (r *productResolver) ReviewSummary(ctx context.Context, obj *model1.Product) (*string, error) {
	pid, err := uuid.Parse(obj.ID)
	if err != nil {
		return nil, nil
	}
	summary, err := r.ReviewSvc.GetProductSummary(ctx, pid, r.activeLocale(ctx))
	if err != nil || summary == "" {
		return nil, nil
	}
	return &summary, nil
}

func (r *productResolver) CustomerCanReview(ctx context.Context, obj *model1.Product) (*model.ReviewEligibility, error) {
	productID, err := productIDFromObj(obj)
	if err != nil {
		return nil, err
	}
	return r.reviewEligibility(ctx, productID)
}

func (r *productResolver) MyReview(ctx context.Context, obj *model1.Product) (*model.OwnReview, error) {
	productID, err := productIDFromObj(obj)
	if err != nil {
		return nil, err
	}
	return r.ownReview(ctx, productID)
}

// Kept for storefronts built before authorName - it words the missing name in English, which is why it was replaced
func (r *reviewResolver) CustomerDisplayName(ctx context.Context, obj *model1.Review) (string, error) {
	if name := r.reviewAuthorName(ctx, obj); name != "" {
		return name, nil
	}
	if obj != nil && (obj.CustomerID == nil || *obj.CustomerID == "") {
		return "Guest", nil
	}
	return "Customer", nil
}

func (r *reviewResolver) AuthorName(ctx context.Context, obj *model1.Review) (*string, error) {
	if name := r.reviewAuthorName(ctx, obj); name != "" {
		return &name, nil
	}
	return nil, nil
}

func (r *reviewResolver) IsGuest(ctx context.Context, obj *model1.Review) (bool, error) {
	return obj != nil && (obj.CustomerID == nil || *obj.CustomerID == ""), nil
}

func (r *reviewResolver) OverallRating(ctx context.Context, obj *model1.Review) (*float64, error) {
	// null when the review carries only free-text / yes-no answers, which the schema allows though it's rare
	return computeOverallRating(obj.Answers), nil
}

func (r *reviewResolver) HelpfulCount(ctx context.Context, obj *model1.Review) (int32, error) {
	// goes through voteCountsFor, so hydrating a whole review list costs one round-trip across the batch rather than N
	counts, err := r.voteCountsFor(ctx, obj)
	if err != nil || counts == nil {
		return 0, err
	}
	return int32(counts.Helpful), nil
}

func (r *reviewResolver) NotHelpfulCount(ctx context.Context, obj *model1.Review) (int32, error) {
	counts, err := r.voteCountsFor(ctx, obj)
	if err != nil || counts == nil {
		return 0, err
	}
	return int32(counts.NotHelpful), nil
}

func (r *reviewResolver) MyVote(ctx context.Context, obj *model1.Review) (int32, error) {
	// 0 means the caller hasn't voted - reads the renderCache batch primed by Product.reviews, and single-review paths fall back to a direct lookup inside cachedMyVote
	if obj == nil || obj.ID == "" {
		return 0, nil
	}
	rid, err := uuid.Parse(obj.ID)
	if err != nil {
		return 0, nil
	}
	v, err := r.cachedMyVote(ctx, rid)
	if err != nil {
		return 0, err
	}
	return int32(v), nil
}

func (r *reviewQuestionResolver) Label(ctx context.Context, obj *model1.ReviewQuestion) (string, error) {
	// reads the hydrated Content slot, falling back to the slug so a prompt is never blank on the storefront
	if obj != nil && obj.Content != nil && obj.Content.Label != "" {
		return obj.Content.Label, nil
	}
	if obj != nil {
		return obj.Slug, nil
	}
	return "", nil
}

func (r *reviewQuestionResolver) HelpText(ctx context.Context, obj *model1.ReviewQuestion) (string, error) {
	if obj != nil && obj.Content != nil {
		return obj.Content.HelpText, nil
	}
	return "", nil
}

func (r *Resolver) Review() ReviewResolver { return &reviewResolver{r} }

func (r *Resolver) ReviewQuestion() ReviewQuestionResolver { return &reviewQuestionResolver{r} }

type (
	reviewResolver         struct{ *Resolver }
	reviewQuestionResolver struct{ *Resolver }
)
