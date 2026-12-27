import { render, type RenderOptions } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement, ReactNode } from "react";

import de from "@/messages/de.json";
import messages from "@/messages/en.json";

function IntlWrapper({ children }: { children: ReactNode }) {
  return (
    <NextIntlClientProvider locale="en" messages={messages}>
      {children}
    </NextIntlClientProvider>
  );
}

// Components read their text through next-intl, so every render gets the real English catalogue - a test asserting on
// "Sign in" is asserting on what a shopper sees. A wrapper rather than a JSX parent, so rerender() keeps the provider
export function renderWithIntl(ui: ReactElement, options?: Omit<RenderOptions, "wrapper">) {
  return render(ui, { wrapper: IntlWrapper, ...options });
}

type Messages = { [key: string]: string | Messages };

function overEnglish(base: Messages, over: Messages): Messages {
  const out: Messages = { ...base };
  for (const [k, v] of Object.entries(over)) {
    const b = out[k];
    out[k] = typeof v === "object" && typeof b === "object" ? overEnglish(b, v) : v;
  }
  return out;
}

// The same render as a German page gets it: the locale, and German laid over English the way i18n/request.ts serves it -
// for what has to follow the page's language, like how a price or a date is written
export function renderInGerman(ui: ReactElement, options?: Omit<RenderOptions, "wrapper">) {
  const merged = overEnglish(messages, de) as typeof messages;
  return render(ui, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <NextIntlClientProvider locale="de" messages={merged}>
        {children}
      </NextIntlClientProvider>
    ),
    ...options,
  });
}
