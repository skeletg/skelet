import type { AssistantProblem } from "./types";

// What the assistant's endpoint refuses a turn with, as the problem its panel words (assistant.problems in the bundled
// template). On its own, apart from the call, so the list of codes the storefront has words for can count these
export const ASSISTANT_PROBLEMS: Readonly<Record<string, AssistantProblem>> = {
  ASSISTANT_UNAVAILABLE: "unavailable",
  ASSISTANT_BUSY: "busy",
  ASSISTANT_RATE_LIMITED: "limited",
  // The general limit, when it is the assistant's endpoint that answers with it
  RATE_LIMITED: "limited",
  ASSISTANT_MESSAGE_INVALID: "invalid",
};
