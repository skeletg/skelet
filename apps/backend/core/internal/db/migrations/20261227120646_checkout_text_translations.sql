-- migrate:up
-- What the merchant names at checkout, in each language the channel sells in. The row on the option, method or payment
-- method stays the wording for every locale without one here - a blank column falls back to it too, so translating a
-- name doesn't mean retyping the instructions
CREATE TABLE public.delivery_option_translations (
    option_id   uuid NOT NULL REFERENCES public.delivery_options(id) ON DELETE CASCADE,
    locale      text NOT NULL,
    name        text DEFAULT ''::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    created_at  timestamp with time zone DEFAULT now() NOT NULL,
    updated_at  timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (option_id, locale)
);
CREATE INDEX idx_delivery_option_translations_locale ON public.delivery_option_translations USING btree (locale);

CREATE TABLE public.shipping_method_translations (
    method_id  uuid NOT NULL REFERENCES public.shipping_methods(id) ON DELETE CASCADE,
    locale     text NOT NULL,
    name       text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (method_id, locale)
);
CREATE INDEX idx_shipping_method_translations_locale ON public.shipping_method_translations USING btree (locale);

-- instructions is the "how to pay" text of an offline method - it overrides the channel's payment/<slug>/instructions
-- setting for the locale
CREATE TABLE public.payment_method_translations (
    payment_method_id uuid NOT NULL REFERENCES public.payment_methods(id) ON DELETE CASCADE,
    locale            text NOT NULL,
    display_name      text DEFAULT ''::text NOT NULL,
    instructions      text DEFAULT ''::text NOT NULL,
    created_at        timestamp with time zone DEFAULT now() NOT NULL,
    updated_at        timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (payment_method_id, locale)
);
CREATE INDEX idx_payment_method_translations_locale ON public.payment_method_translations USING btree (locale);

-- migrate:down
DROP TABLE IF EXISTS public.payment_method_translations;
DROP TABLE IF EXISTS public.shipping_method_translations;
DROP TABLE IF EXISTS public.delivery_option_translations;
