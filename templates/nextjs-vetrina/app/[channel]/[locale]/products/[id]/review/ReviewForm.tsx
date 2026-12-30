"use client";

import { useMemo, useRef, useState, type ChangeEvent } from "react";
import { useTranslations } from "next-intl";

import { FieldErrors, FormErrors, useErrorText } from "@/app/components/account/AccountUI";
import { useActionForm } from "@skelet/storefront-react/forms/use-action-form";
import type { OwnReview, ReviewQuestionWire } from "@skelet/storefront-next/reviews/read";
import {
  requestReviewMediaUploadAction,
  submitReviewAction,
} from "@skelet/storefront-next/reviews/actions";
import { responseRefusalMessage } from "@skelet/storefront-core/errors/http";
import { REVIEW_LIMITS, reviewSchema } from "@skelet/storefront-core/reviews/schemas";

type MediaItem =
  | { kind: "uploading"; key: string; filename: string }
  | { kind: "ready"; assetId: string; filename: string; previewUrl: string; mimeType: string }
  | { kind: "error"; key: string; filename: string; error: string };

// What the customer already wrote, as the form's starting state. Submitting replaces the whole review, so an
// edit that started blank would wipe every answer and file the customer didn't re-enter
function startingAnswers(initial: OwnReview | null | undefined) {
  const ratings: Record<string, number> = {};
  const bools: Record<string, boolean> = {};
  const texts: Record<string, string> = {};
  for (const a of initial?.review.answers ?? []) {
    if (a.rating != null) ratings[a.question.id] = a.rating;
    if (a.boolValue != null) bools[a.question.id] = a.boolValue;
    if (a.text) texts[a.question.id] = a.text;
  }
  return { ratings, bools, texts };
}

function startingMedia(initial: OwnReview | null | undefined): MediaItem[] {
  if (!initial) return [];
  // mediaAssetIds runs alongside review.media, file for file
  return initial.review.media.flatMap((m, i): MediaItem[] => {
    const assetId = initial.mediaAssetIds[i];
    return assetId ? [{ kind: "ready", assetId, filename: "", previewUrl: m.url, mimeType: m.mimeType }] : [];
  });
}

export function ReviewForm({
  productId,
  questions,
  isGuest,
  initial,
}: {
  productId: string;
  questions: ReviewQuestionWire[];
  // When true, the visitor has no JWT cookie
  isGuest: boolean;
  // The customer's own review when they are editing it
  initial?: OwnReview | null;
}) {
  const t = useTranslations("product.reviewForm");
  const errorText = useErrorText();
  const schema = useMemo(() => reviewSchema({ guest: isGuest }), [isGuest]);
  const {
    form,
    fields,
    formAction,
    onSubmit,
    pending: isPending,
  } = useActionForm(submitReviewAction, schema, {
    defaultValue: initial ? { title: initial.review.title, body: initial.review.body } : undefined,
  });
  const [media, setMedia] = useState<MediaItem[]>(() => startingMedia(initial));
  // The files of the last pick that went over the limit, by name
  const [leftOut, setLeftOut] = useState<string[]>([]);
  const fileInputRef = useRef<HTMLInputElement>(null);
  // A file that failed to upload holds no place: only what is attached or on its way counts
  const held = media.filter((m) => m.kind !== "error").length;
  const full = held >= REVIEW_LIMITS.mediaFiles;

  const [ratings, setRatings] = useState<Record<string, number>>(() => startingAnswers(initial).ratings);
  const [bools, setBools] = useState<Record<string, boolean>>(() => startingAnswers(initial).bools);
  const [texts, setTexts] = useState<Record<string, string>>(() => startingAnswers(initial).texts);

  async function onFilesChange(e: ChangeEvent<HTMLInputElement>) {
    const files = Array.from(e.target.files ?? []);
    if (files.length === 0) return;
    if (fileInputRef.current) fileInputRef.current.value = "";

    // Every file that fits takes its place before the first upload starts, so a second pick made while these are
    // still going up counts them
    const room = Math.max(0, REVIEW_LIMITS.mediaFiles - held);
    const taken = files.slice(0, room).map((file) => ({
      file,
      key: `${file.name}-${file.size}-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
    }));
    setLeftOut(files.slice(room).map((file) => file.name));
    setMedia((prev) => [...prev, ...taken.map(({ file, key }): MediaItem => ({ kind: "uploading", key, filename: file.name }))]);

    for (const { file, key } of taken) {
      try {
        const req = await requestReviewMediaUploadAction({
          productId,
          filename: file.name,
          mimeType: file.type || "application/octet-stream",
          sizeBytes: file.size,
        });
        // A refusal the storefront has words for arrives as a forms.errors key, anything else as the backend's text
        if (!req.ok) throw new Error(errorText(req.error));
        const put = await fetch(req.uploadUrl, {
          method: "PUT",
          body: file,
          headers: { "Content-Type": file.type || "application/octet-stream" },
        });
        // The store's own reason when it gave one - object storage answers in XML, which is no sentence
        if (!put.ok) throw new Error((await responseRefusalMessage(put)) ?? t("uploadFailedStatus", { status: put.status }));
        const previewUrl = URL.createObjectURL(file);
        setMedia((prev) =>
          prev.map((m) =>
            m.kind === "uploading" && m.key === key
              ? {
                  kind: "ready",
                  assetId: req.assetId,
                  filename: file.name,
                  previewUrl,
                  mimeType: file.type || "application/octet-stream",
                }
              : m,
          ),
        );
      } catch (err) {
        const message = err instanceof Error ? err.message : t("uploadFailed");
        setMedia((prev) =>
          prev.map((m) =>
            m.kind === "uploading" && m.key === key
              ? { kind: "error", key, filename: file.name, error: message }
              : m,
          ),
        );
      }
    }
  }

  function removeMedia(key: string) {
    setMedia((prev) => prev.filter((m) => (m.kind === "ready" ? m.assetId !== key : m.key !== key)));
    setLeftOut([]);
  }

  const readyAssetIds = media
    .filter((m): m is Extract<MediaItem, { kind: "ready" }> => m.kind === "ready")
    .map((m) => m.assetId);

  // Required questions block submission
  const missingRequired = questions
    .filter((q) => q.isRequired)
    .filter((q) => {
      switch (q.inputType) {
        case "RATING_1_5":
          return !ratings[q.id];
        case "YES_NO":
          return bools[q.id] === undefined;
        case "FREE_TEXT":
          return !(texts[q.id] ?? "").trim();
        default:
          return false;
      }
    });

  return (
    <form
      id={form.id}
      onSubmit={onSubmit}
      action={formAction}
      noValidate
      className="mt-6 grid gap-6"
    >
      <input type="hidden" name="productId" value={productId} />
      <input type="hidden" name="mediaAssetIds" value={readyAssetIds.join(",")} />

      {isGuest ? (
        <fieldset className="grid gap-4 rounded-lg border p-4">
          <legend className="px-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            {t("aboutYou")}
          </legend>
          <div className="grid gap-2">
            <label htmlFor="rv-name" className="text-sm font-medium">
              {t("displayName")} <span className="text-red-500">*</span>
            </label>
            <input
              id="rv-name"
              key={fields.guestName.key}
              name={fields.guestName.name}
              defaultValue={fields.guestName.initialValue ?? ""}
              aria-invalid={fields.guestName.errors ? true : undefined}
              aria-describedby={fields.guestName.errors ? fields.guestName.errorId : undefined}
              type="text"
              required
              maxLength={REVIEW_LIMITS.guestName}
              className="rounded-md border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-ring"
              placeholder={t("displayNamePlaceholder")}
              autoComplete="name"
            />
            {fields.guestName.errors ? (
              <FieldErrors id={fields.guestName.errorId} errors={fields.guestName.errors} />
            ) : null}
          </div>
          <div className="grid gap-2">
            <label htmlFor="rv-email" className="text-sm font-medium">
              {t("emailOptional")}
            </label>
            <input
              id="rv-email"
              key={fields.guestEmail.key}
              name={fields.guestEmail.name}
              defaultValue={fields.guestEmail.initialValue ?? ""}
              aria-invalid={fields.guestEmail.errors ? true : undefined}
              aria-describedby={fields.guestEmail.errors ? fields.guestEmail.errorId : undefined}
              type="email"
              maxLength={REVIEW_LIMITS.guestEmail}
              className="rounded-md border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-ring"
              placeholder={t("emailPlaceholder")}
              autoComplete="email"
            />
            {fields.guestEmail.errors ? (
              <FieldErrors id={fields.guestEmail.errorId} errors={fields.guestEmail.errors} />
            ) : null}
          </div>
        </fieldset>
      ) : null}

      <fieldset className="grid gap-2">
        <label htmlFor="rv-title" className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          {t("titleOptional")}
        </label>
        <input
          id="rv-title"
          key={fields.title.key}
          name={fields.title.name}
          defaultValue={fields.title.initialValue ?? ""}
          aria-invalid={fields.title.errors ? true : undefined}
          aria-describedby={fields.title.errors ? fields.title.errorId : undefined}
          type="text"
          maxLength={REVIEW_LIMITS.title}
          className="rounded-md border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-ring"
          placeholder={t("titlePlaceholder")}
        />
        {fields.title.errors ? (
          <FieldErrors id={fields.title.errorId} errors={fields.title.errors} />
        ) : null}
      </fieldset>

      <fieldset className="grid gap-2">
        <label htmlFor="rv-body" className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          {t("body")}
        </label>
        <textarea
          id="rv-body"
          key={fields.body.key}
          name={fields.body.name}
          defaultValue={fields.body.initialValue ?? ""}
          aria-invalid={fields.body.errors ? true : undefined}
          aria-describedby={fields.body.errors ? fields.body.errorId : undefined}
          rows={4}
          maxLength={REVIEW_LIMITS.body}
          className="rounded-md border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-ring"
          placeholder={t("bodyPlaceholder")}
        />
        {fields.body.errors ? (
          <FieldErrors id={fields.body.errorId} errors={fields.body.errors} />
        ) : null}
      </fieldset>

      {questions.length > 0 ? (
        <fieldset className="grid gap-4 rounded-lg border p-4">
          <legend className="px-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            {t("rate")}
          </legend>
          {questions.map((q) => (
            <QuestionField
              key={q.id}
              question={q}
              rating={ratings[q.id]}
              setRating={(v) => setRatings((p) => ({ ...p, [q.id]: v }))}
              bool={bools[q.id]}
              setBool={(v) => setBools((p) => ({ ...p, [q.id]: v }))}
              text={texts[q.id] ?? ""}
              setText={(v) => setTexts((p) => ({ ...p, [q.id]: v }))}
            />
          ))}
        </fieldset>
      ) : null}

      <fieldset className="grid gap-2">
        <label htmlFor="rv-media" className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          {t("media")}
        </label>
        <input
          ref={fileInputRef}
          id="rv-media"
          type="file"
          accept="image/*,video/mp4,video/webm,video/quicktime"
          multiple
          disabled={full}
          aria-describedby="rv-media-limit"
          onChange={onFilesChange}
          className="text-sm disabled:cursor-not-allowed disabled:opacity-60"
        />
        <p id="rv-media-limit" className="text-xs text-muted-foreground">
          {full ? t("mediaFull", { max: REVIEW_LIMITS.mediaFiles }) : t("mediaLimit", { max: REVIEW_LIMITS.mediaFiles })}
        </p>
        {leftOut.length > 0 ? (
          <p role="alert" className="text-xs text-red-700">
            {t("mediaLeftOut", { max: REVIEW_LIMITS.mediaFiles, names: leftOut.join(", ") })}
          </p>
        ) : null}
        {fields.mediaAssetIds.errors ? <FieldErrors errors={fields.mediaAssetIds.errors} /> : null}
        {media.length > 0 ? (
          <ul className="mt-2 grid grid-cols-3 gap-2 sm:grid-cols-4">
            {media.map((m) => (
              <li key={m.kind === "ready" ? m.assetId : m.key} className="relative rounded-md border p-1">
                {m.kind === "ready" ? (
                  m.mimeType.startsWith("video/") ? (
                    <video src={m.previewUrl} className="aspect-square w-full rounded bg-black object-cover" />
                  ) : (
                    /* eslint-disable-next-line @next/next/no-img-element */
                    <img src={m.previewUrl} alt={m.filename || t("attachedFile")} className="aspect-square w-full rounded object-cover" />
                  )
                ) : m.kind === "uploading" ? (
                  <div className="flex aspect-square w-full items-center justify-center rounded bg-muted text-[10px] text-muted-foreground">
                    {t("uploading")}
                  </div>
                ) : (
                  <div className="flex aspect-square w-full items-center justify-center rounded bg-red-500/10 p-1 text-center text-[10px] text-red-600">
                    {m.error}
                  </div>
                )}
                <button
                  type="button"
                  onClick={() =>
                    removeMedia(m.kind === "ready" ? m.assetId : m.key)
                  }
                  className="absolute right-1 top-1 rounded-sm bg-black/60 px-1.5 text-[10px] text-white"
                  aria-label={m.filename ? t("removeFile", { name: m.filename }) : t("removeAttachedFile")}
                >
                  ✕
                </button>
              </li>
            ))}
          </ul>
        ) : null}
      </fieldset>

      <FormErrors errors={form.errors} />

      <div className="flex items-center justify-end gap-3">
        {missingRequired.length > 0 ? (
          <p className="text-xs text-amber-600">
            {t("required", {
              labels: missingRequired.map((q) => q.label).join(", "),
            })}
          </p>
        ) : null}
        <button
          type="submit"
          disabled={isPending}
          className="inline-flex h-11 items-center justify-center rounded-md bg-primary px-6 text-sm font-medium text-primary-foreground transition-colors hover:bg-primary/90 disabled:cursor-not-allowed disabled:bg-muted disabled:text-muted-foreground"
        >
          {isPending ? t("submitting") : initial ? t("update") : t("submit")}
        </button>
      </div>
    </form>
  );
}

function QuestionField({
  question,
  rating,
  setRating,
  bool,
  setBool,
  text,
  setText,
}: {
  question: ReviewQuestionWire;
  rating: number | undefined;
  setRating: (v: number) => void;
  bool: boolean | undefined;
  setBool: (v: boolean) => void;
  text: string;
  setText: (v: string) => void;
}) {
  const t = useTranslations("product.reviewForm");
  const tc = useTranslations("common");
  return (
    <div className="grid gap-2">
      <input
        type="hidden"
        name={`answer.${question.id}.inputType`}
        value={question.inputType}
      />
      <div>
        <label className="text-sm font-medium">
          {question.label}
          {question.isRequired ? <span className="text-red-500">*</span> : null}
        </label>
        {question.helpText ? (
          <p className="text-xs text-muted-foreground">{question.helpText}</p>
        ) : null}
      </div>

      {question.inputType === "RATING_1_5" ? (
        <div className="flex items-center gap-1">
          {[1, 2, 3, 4, 5].map((n) => (
            <button
              key={n}
              type="button"
              onClick={() => setRating(n)}
              className={`flex h-9 w-9 items-center justify-center rounded text-lg transition ${
                rating != null && rating >= n
                  ? "text-amber-500"
                  : "text-border hover:text-muted-foreground"
              }`}
              aria-label={t("stars", { count: n })}
            >
              ★
            </button>
          ))}
          <input
            type="hidden"
            name={`answer.${question.id}.rating`}
            value={rating ?? ""}
          />
        </div>
      ) : null}

      {question.inputType === "YES_NO" ? (
        <div className="flex items-center gap-2">
          {[
            { label: tc("yes"), value: true },
            { label: tc("no"), value: false },
          ].map((opt) => (
            <button
              key={opt.label}
              type="button"
              onClick={() => setBool(opt.value)}
              className={`rounded-md border px-3 py-1 text-xs transition ${
                bool === opt.value
                  ? "border-foreground bg-foreground text-background"
                  : "border-border hover:border-ring"
              }`}
            >
              {opt.label}
            </button>
          ))}
          <input
            type="hidden"
            name={`answer.${question.id}.bool`}
            value={bool === undefined ? "" : bool ? "true" : "false"}
          />
        </div>
      ) : null}

      {question.allowComment || question.inputType === "FREE_TEXT" ? (
        <textarea
          name={`answer.${question.id}.text`}
          value={text}
          onChange={(e) => setText(e.target.value)}
          rows={2}
          maxLength={REVIEW_LIMITS.answerText}
          placeholder={
            question.inputType === "FREE_TEXT"
              ? t("answer")
              : t("comment")
          }
          className="rounded-md border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-ring"
        />
      ) : null}
    </div>
  );
}
