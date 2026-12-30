import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Field, FieldErrors, FormErrors } from "@/app/components/account/AccountUI";
import { renderInGerman, renderWithIntl } from "@/app/test/render";

const meta = (over: Partial<Parameters<typeof Field>[0]["field"] & object> = {}) => ({
  id: "f-email",
  name: "email",
  key: "k1",
  initialValue: "ana@example.com",
  errors: undefined as string[] | undefined,
  errorId: "f-email-error",
  descriptionId: "f-email-description",
  ...over,
});

describe("Field", () => {
  it("names the input by its label alone and links the hint as a description", () => {
    renderWithIntl(<Field label="Password" name="password" type="password" hint="At least 8 characters." />);
    const input = screen.getByLabelText("Password");
    expect(input).toHaveAccessibleName("Password");
    expect(input).toHaveAccessibleDescription("At least 8 characters.");
  });

  it("takes value and name from a Conform field", () => {
    renderWithIntl(<Field label="Email" field={meta()} type="email" />);
    const input = screen.getByLabelText("Email");
    expect(input).toHaveValue("ana@example.com");
    expect(input).toHaveAttribute("name", "email");
    expect(input).not.toHaveAttribute("aria-invalid");
  });

  it("translates an error key, marks the input invalid and describes it with the error", () => {
    renderWithIntl(<Field label="Email" field={meta({ errors: ["email"] })} type="email" />);
    const input = screen.getByLabelText("Email");
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(input).toHaveAccessibleDescription("Enter a valid email address.");
  });
});

describe("FormErrors", () => {
  it("shows a key translated and backend text verbatim", () => {
    const { rerender } = renderWithIntl(<FormErrors errors={["signInFailed"]} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Sign in failed.");
    rerender(<FormErrors errors={["Invalid email or password."]} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Invalid email or password.");
  });

  it("renders nothing without errors", () => {
    const { container } = renderWithIntl(<FormErrors errors={[]} />);
    expect(container).toBeEmptyDOMElement();
  });

  // A failure that was the store's arrives as its sentence and "ref:<request id>": the id is what the shopper quotes
  it("shows a fault's sentence with its reference, and never the reference as a message", () => {
    renderWithIntl(<FormErrors errors={["serverFault", "ref:01JH30C5V2W9K7D4"]} />);
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Something went wrong on our side. Please try again in a moment.");
    expect(screen.getByTestId("error-reference")).toHaveTextContent("ref: 01JH30C5V2W9K7D4");
    expect(alert).not.toHaveTextContent("ref:01JH30C5V2W9K7D4");
  });

  it("shows no reference line for a refusal", () => {
    renderWithIntl(<FormErrors errors={["couponExpired"]} />);
    expect(screen.getByRole("alert")).toHaveTextContent("This code has expired.");
    expect(screen.queryByTestId("error-reference")).toBeNull();
  });

  it("says a refusal in German on a German page", () => {
    renderInGerman(<FormErrors errors={["invalidCredentials"]} />);
    expect(screen.getByRole("alert")).toHaveTextContent("E-Mail-Adresse oder Passwort ist falsch.");
  });
});

describe("FieldErrors", () => {
  // The coupon box: a refused code is the field's error, and a fault there carries its reference too
  it("shows a field's fault with its reference", () => {
    renderWithIntl(<FieldErrors id="code-error" errors={["storeUnreachable", "ref:req-9"]} />);
    expect(screen.getByText("We couldn't reach the store just now. Please try again in a moment.")).toBeInTheDocument();
    expect(screen.getByTestId("error-reference")).toHaveTextContent("ref: req-9");
  });

  it("shows the first message of a field with several", () => {
    renderWithIntl(<FieldErrors errors={["required", "email"]} />);
    expect(screen.getByText("This field is required.")).toBeInTheDocument();
    expect(screen.queryByTestId("error-reference")).toBeNull();
  });
});
