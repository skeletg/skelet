/** Internal type. DO NOT USE DIRECTLY. */
type Exact<T extends { [key: string]: unknown }> = { [K in keyof T]: T[K] };
/** Internal type. DO NOT USE DIRECTLY. */
export type Incremental<T> = T | { [P in keyof T]?: P extends ' $fragmentName' | '__typename' ? T[P] : never };
import type * as Types from '../../graphql/schema.types';

import type { TypedDocumentNode as DocumentNode } from '@graphql-typed-document-node/core';
export type CreatePromotionRuleInput = {
  actions?: Array<PromotionActionInput> | null | undefined;
  bannerMediaId?: string | number | null | undefined;
  channelId?: string | number | null | undefined;
  conditions?: Array<PromotionConditionInput> | null | undefined;
  description?: string | null | undefined;
  exclusivityGroup?: string | null | undefined;
  isActive?: boolean | null | undefined;
  labelMediaId?: string | number | null | undefined;
  maxUses?: number | null | undefined;
  name: string;
  perCustomerLimit?: number | null | undefined;
  pillBgColor?: string | null | undefined;
  pillText?: string | null | undefined;
  pillTextColor?: string | null | undefined;
  priority?: number | null | undefined;
  publicLabel?: string | null | undefined;
  requiresCode?: boolean | null | undefined;
  scheduleJson?: unknown;
  slug: string;
  stopAfterApply?: PromotionStopMode | null | undefined;
  validFrom?: string | null | undefined;
  validTo?: string | null | undefined;
};

export type PromotionActionInput = {
  params: unknown;
  paramsVersion?: number | null | undefined;
  sortOrder?: number | null | undefined;
  type: string;
};

export type PromotionConditionInput = {
  params: unknown;
  paramsVersion?: number | null | undefined;
  sortOrder?: number | null | undefined;
  type: string;
};

export type PromotionSimulationInput = {
  appliedCodes?: Array<string> | null | undefined;
  channelId?: string | number | null | undefined;
  countryCode?: string | null | undefined;
  currency?: string | null | undefined;
  customerGroupSlug?: string | null | undefined;
  customerSegmentSlugs?: Array<string> | null | undefined;
  lines: Array<PromotionSimulationLineInput>;
  subtotalCents: number;
};

export type PromotionSimulationLineInput = {
  categoryIds?: Array<string | number> | null | undefined;
  productKind?: string | null | undefined;
  productSku: string;
  quantity: number;
  unitPriceCents: number;
};

export type PromotionStopMode =
  | 'ALL'
  | 'NONE'
  | 'SAME_ACTION_TYPE';

export type UpdatePromotionCodeInput = {
  code?: string | null | undefined;
  id: string | number;
  isActive?: boolean | null | undefined;
  maxUses?: number | null | undefined;
  perCustomerLimit?: number | null | undefined;
  restrictedToEmail?: string | null | undefined;
  validFrom?: string | null | undefined;
  validTo?: string | null | undefined;
};

export type UpdatePromotionRuleInput = {
  actions?: Array<PromotionActionInput> | null | undefined;
  bannerMediaId?: string | number | null | undefined;
  channelId?: string | number | null | undefined;
  clearMaxUses?: boolean | null | undefined;
  clearPerCustomerLimit?: boolean | null | undefined;
  clearValidFrom?: boolean | null | undefined;
  clearValidTo?: boolean | null | undefined;
  conditions?: Array<PromotionConditionInput> | null | undefined;
  description?: string | null | undefined;
  exclusivityGroup?: string | null | undefined;
  id: string | number;
  isActive?: boolean | null | undefined;
  labelMediaId?: string | number | null | undefined;
  maxUses?: number | null | undefined;
  name?: string | null | undefined;
  perCustomerLimit?: number | null | undefined;
  pillBgColor?: string | null | undefined;
  pillText?: string | null | undefined;
  pillTextColor?: string | null | undefined;
  priority?: number | null | undefined;
  publicLabel?: string | null | undefined;
  requiresCode?: boolean | null | undefined;
  scheduleJson?: unknown;
  slug?: string | null | undefined;
  stopAfterApply?: PromotionStopMode | null | undefined;
  validFrom?: string | null | undefined;
  validTo?: string | null | undefined;
};

export type UpsertPromotionRuleContentInput = {
  label: string;
  locale: string;
  pillText?: string | null | undefined;
  ruleId: string | number;
  terms?: string | null | undefined;
};

export type PromotionConditionFieldsFragment = { id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number };

export type PromotionActionFieldsFragment = { id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number };

export type PromotionCodeFieldsFragment = { id: string, ruleId: string, code: string, maxUses: number | null, perCustomerLimit: number | null, validFrom: string | null, validTo: string | null, restrictedToEmail: string, usedCount: number, isActive: boolean, createdAt: string, updatedAt: string };

export type PromotionRuleFieldsFragment = { id: string, slug: string, name: string, description: string, publicLabel: string, channelId: string | null, requiresCode: boolean, priority: number, stopAfterApply: Types.PromotionStopMode, exclusivityGroup: string, validFrom: string | null, validTo: string | null, scheduleJson: unknown, maxUses: number | null, perCustomerLimit: number | null, usedCount: number, isActive: boolean, labelMediaId: string | null, bannerMediaId: string | null, pillText: string, pillTextColor: string, pillBgColor: string, createdAt: string, updatedAt: string, conditions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }>, actions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }> };

export type PromotionRuleQueryVariables = Exact<{
  id: string | number;
}>;


export type PromotionRuleQuery = { promotionRule: { id: string, slug: string, name: string, description: string, publicLabel: string, channelId: string | null, requiresCode: boolean, priority: number, stopAfterApply: Types.PromotionStopMode, exclusivityGroup: string, validFrom: string | null, validTo: string | null, scheduleJson: unknown, maxUses: number | null, perCustomerLimit: number | null, usedCount: number, isActive: boolean, labelMediaId: string | null, bannerMediaId: string | null, pillText: string, pillTextColor: string, pillBgColor: string, createdAt: string, updatedAt: string, contents: Array<{ locale: string, label: string, terms: string, updatedAt: string }>, conditions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }>, actions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }> } | null };

export type PromotionRuleCodesQueryVariables = Exact<{
  id: string | number;
  search?: string | null | undefined;
  isActive?: boolean | null | undefined;
  limit?: number | null | undefined;
  offset?: number | null | undefined;
}>;


export type PromotionRuleCodesQuery = { promotionRule: { id: string, codes: { totalCount: number, items: Array<{ id: string, ruleId: string, code: string, maxUses: number | null, perCustomerLimit: number | null, validFrom: string | null, validTo: string | null, restrictedToEmail: string, usedCount: number, isActive: boolean, createdAt: string, updatedAt: string }> } } | null };

export type PromotionConditionTypesQueryVariables = Exact<{ [key: string]: never; }>;


export type PromotionConditionTypesQuery = { promotionConditionTypes: Array<{ slug: string, label: string, description: string, paramsSchema: unknown }> };

export type PromotionActionTypesQueryVariables = Exact<{ [key: string]: never; }>;


export type PromotionActionTypesQuery = { promotionActionTypes: Array<{ slug: string, label: string, description: string, paramsSchema: unknown }> };

export type CreatePromotionRuleMutationVariables = Exact<{
  input: Types.CreatePromotionRuleInput;
}>;


export type CreatePromotionRuleMutation = { createPromotionRule: { id: string, slug: string, name: string, description: string, publicLabel: string, channelId: string | null, requiresCode: boolean, priority: number, stopAfterApply: Types.PromotionStopMode, exclusivityGroup: string, validFrom: string | null, validTo: string | null, scheduleJson: unknown, maxUses: number | null, perCustomerLimit: number | null, usedCount: number, isActive: boolean, labelMediaId: string | null, bannerMediaId: string | null, pillText: string, pillTextColor: string, pillBgColor: string, createdAt: string, updatedAt: string, conditions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }>, actions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }> } };

export type UpdatePromotionRuleMutationVariables = Exact<{
  input: Types.UpdatePromotionRuleInput;
}>;


export type UpdatePromotionRuleMutation = { updatePromotionRule: { id: string, slug: string, name: string, description: string, publicLabel: string, channelId: string | null, requiresCode: boolean, priority: number, stopAfterApply: Types.PromotionStopMode, exclusivityGroup: string, validFrom: string | null, validTo: string | null, scheduleJson: unknown, maxUses: number | null, perCustomerLimit: number | null, usedCount: number, isActive: boolean, labelMediaId: string | null, bannerMediaId: string | null, pillText: string, pillTextColor: string, pillBgColor: string, createdAt: string, updatedAt: string, conditions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }>, actions: Array<{ id: string, type: string, params: unknown, paramsVersion: number, sortOrder: number }> } };

export type DeletePromotionRuleMutationVariables = Exact<{
  id: string | number;
}>;


export type DeletePromotionRuleMutation = { deletePromotionRule: boolean };

export type ReorderPromotionRulesMutationVariables = Exact<{
  ruleIds: Array<string | number> | string | number;
}>;


export type ReorderPromotionRulesMutation = { reorderPromotionRules: boolean };

export type PromotionsHubQueryVariables = Exact<{
  start?: string | null | undefined;
  end?: string | null | undefined;
}>;


export type PromotionsHubQuery = { promotionRules: { totalCount: number, items: Array<{ id: string, slug: string, name: string, channelId: string | null, priority: number, requiresCode: boolean, isActive: boolean, usedCount: number, maxUses: number | null, stopAfterApply: Types.PromotionStopMode, validFrom: string | null, validTo: string | null, actions: Array<{ type: string }> }> }, promotionAnalyticsTotals: { redemptionCount: number, discountTotalCents: number, uniqueCustomers: number }, promotionAnalytics: Array<{ ruleId: string, redemptionCount: number, discountTotalCents: number, uniqueCustomers: number, orderRevenueCents: number }>, promotionAnalyticsDaily: Array<{ date: string, redemptionCount: number, discountTotalCents: number }> };

export type PromotionDetailAnalyticsQueryVariables = Exact<{
  start?: string | null | undefined;
  end?: string | null | undefined;
  ruleId?: string | number | null | undefined;
}>;


export type PromotionDetailAnalyticsQuery = { promotionAnalytics: Array<{ ruleId: string, redemptionCount: number, discountTotalCents: number, uniqueCustomers: number, orderRevenueCents: number }>, promotionAnalyticsDaily: Array<{ date: string, redemptionCount: number, discountTotalCents: number }> };

export type SimulatePromotionQueryVariables = Exact<{
  input: Types.PromotionSimulationInput;
}>;


export type SimulatePromotionQuery = { simulatePromotion: { appliedRuleIds: Array<string>, subtotalDiscountCents: number, freeShipping: boolean, trace: Array<{ ruleId: string, ruleSlug: string, priority: number, matched: boolean, skipReason: string, discountCents: number, stopAfterApply: Types.PromotionStopMode }> } };

export type UpsertPromotionRuleContentMutationVariables = Exact<{
  input: Types.UpsertPromotionRuleContentInput;
}>;


export type UpsertPromotionRuleContentMutation = { upsertPromotionRuleContent: { locale: string, label: string, terms: string } };

export type DeletePromotionRuleContentMutationVariables = Exact<{
  ruleId: string | number;
  locale: string;
}>;


export type DeletePromotionRuleContentMutation = { deletePromotionRuleContent: boolean };

export type GeneratePromotionCodesMutationVariables = Exact<{
  ruleId: string | number;
  pattern: string;
  count: number;
  prefix?: string | null | undefined;
  suffix?: string | null | undefined;
}>;


export type GeneratePromotionCodesMutation = { generatePromotionCodes: Array<{ id: string, ruleId: string, code: string, maxUses: number | null, perCustomerLimit: number | null, validFrom: string | null, validTo: string | null, restrictedToEmail: string, usedCount: number, isActive: boolean, createdAt: string, updatedAt: string }> };

export type UpdatePromotionCodeMutationVariables = Exact<{
  input: Types.UpdatePromotionCodeInput;
}>;


export type UpdatePromotionCodeMutation = { updatePromotionCode: { id: string, ruleId: string, code: string, maxUses: number | null, perCustomerLimit: number | null, validFrom: string | null, validTo: string | null, restrictedToEmail: string, usedCount: number, isActive: boolean, createdAt: string, updatedAt: string } };

export type DeletePromotionCodeMutationVariables = Exact<{
  id: string | number;
}>;


export type DeletePromotionCodeMutation = { deletePromotionCode: boolean };

export type PromotionTotalsQueryVariables = Exact<{
  start?: string | null | undefined;
  end?: string | null | undefined;
}>;


export type PromotionTotalsQuery = { promotionAnalyticsTotals: { redemptionCount: number, discountTotalCents: number, uniqueCustomers: number } };

export type CustomerSegmentsListQueryVariables = Exact<{
  limit?: number | null | undefined;
  offset?: number | null | undefined;
}>;


export type CustomerSegmentsListQuery = { customerSegments: { totalCount: number, items: Array<{ id: string, slug: string, name: string, description: string, isActive: boolean, memberCount: number }> } };

export const PromotionCodeFieldsFragmentDoc = {"kind":"Document","definitions":[{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionCodeFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCode"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"code"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"restrictedToEmail"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<PromotionCodeFieldsFragment, unknown>;
export const PromotionConditionFieldsFragmentDoc = {"kind":"Document","definitions":[{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionConditionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCondition"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}}]} as unknown as DocumentNode<PromotionConditionFieldsFragment, unknown>;
export const PromotionActionFieldsFragmentDoc = {"kind":"Document","definitions":[{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionActionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionAction"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}}]} as unknown as DocumentNode<PromotionActionFieldsFragment, unknown>;
export const PromotionRuleFieldsFragmentDoc = {"kind":"Document","definitions":[{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionRuleFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionRule"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"name"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"publicLabel"}},{"kind":"Field","name":{"kind":"Name","value":"channelId"}},{"kind":"Field","name":{"kind":"Name","value":"requiresCode"}},{"kind":"Field","name":{"kind":"Name","value":"priority"}},{"kind":"Field","name":{"kind":"Name","value":"stopAfterApply"}},{"kind":"Field","name":{"kind":"Name","value":"exclusivityGroup"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"scheduleJson"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"labelMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"bannerMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"pillText"}},{"kind":"Field","name":{"kind":"Name","value":"pillTextColor"}},{"kind":"Field","name":{"kind":"Name","value":"pillBgColor"}},{"kind":"Field","name":{"kind":"Name","value":"conditions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionConditionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"actions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionActionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionConditionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCondition"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionActionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionAction"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}}]} as unknown as DocumentNode<PromotionRuleFieldsFragment, unknown>;
export const PromotionRuleDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionRule"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"id"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionRule"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"id"},"value":{"kind":"Variable","name":{"kind":"Name","value":"id"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionRuleFields"}},{"kind":"Field","name":{"kind":"Name","value":"contents"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"locale"}},{"kind":"Field","name":{"kind":"Name","value":"label"}},{"kind":"Field","name":{"kind":"Name","value":"terms"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionConditionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCondition"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionActionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionAction"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionRuleFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionRule"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"name"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"publicLabel"}},{"kind":"Field","name":{"kind":"Name","value":"channelId"}},{"kind":"Field","name":{"kind":"Name","value":"requiresCode"}},{"kind":"Field","name":{"kind":"Name","value":"priority"}},{"kind":"Field","name":{"kind":"Name","value":"stopAfterApply"}},{"kind":"Field","name":{"kind":"Name","value":"exclusivityGroup"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"scheduleJson"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"labelMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"bannerMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"pillText"}},{"kind":"Field","name":{"kind":"Name","value":"pillTextColor"}},{"kind":"Field","name":{"kind":"Name","value":"pillBgColor"}},{"kind":"Field","name":{"kind":"Name","value":"conditions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionConditionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"actions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionActionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<PromotionRuleQuery, PromotionRuleQueryVariables>;
export const PromotionRuleCodesDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionRuleCodes"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"id"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"search"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"String"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"isActive"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Boolean"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"limit"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Int"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"offset"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Int"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionRule"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"id"},"value":{"kind":"Variable","name":{"kind":"Name","value":"id"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"codes"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"search"},"value":{"kind":"Variable","name":{"kind":"Name","value":"search"}}},{"kind":"Argument","name":{"kind":"Name","value":"isActive"},"value":{"kind":"Variable","name":{"kind":"Name","value":"isActive"}}},{"kind":"Argument","name":{"kind":"Name","value":"limit"},"value":{"kind":"Variable","name":{"kind":"Name","value":"limit"}}},{"kind":"Argument","name":{"kind":"Name","value":"offset"},"value":{"kind":"Variable","name":{"kind":"Name","value":"offset"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"items"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionCodeFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"totalCount"}}]}}]}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionCodeFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCode"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"code"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"restrictedToEmail"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<PromotionRuleCodesQuery, PromotionRuleCodesQueryVariables>;
export const PromotionConditionTypesDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionConditionTypes"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionConditionTypes"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"label"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"paramsSchema"}}]}}]}}]} as unknown as DocumentNode<PromotionConditionTypesQuery, PromotionConditionTypesQueryVariables>;
export const PromotionActionTypesDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionActionTypes"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionActionTypes"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"label"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"paramsSchema"}}]}}]}}]} as unknown as DocumentNode<PromotionActionTypesQuery, PromotionActionTypesQueryVariables>;
export const CreatePromotionRuleDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"CreatePromotionRule"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"input"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"CreatePromotionRuleInput"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"createPromotionRule"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"input"},"value":{"kind":"Variable","name":{"kind":"Name","value":"input"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionRuleFields"}}]}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionConditionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCondition"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionActionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionAction"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionRuleFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionRule"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"name"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"publicLabel"}},{"kind":"Field","name":{"kind":"Name","value":"channelId"}},{"kind":"Field","name":{"kind":"Name","value":"requiresCode"}},{"kind":"Field","name":{"kind":"Name","value":"priority"}},{"kind":"Field","name":{"kind":"Name","value":"stopAfterApply"}},{"kind":"Field","name":{"kind":"Name","value":"exclusivityGroup"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"scheduleJson"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"labelMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"bannerMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"pillText"}},{"kind":"Field","name":{"kind":"Name","value":"pillTextColor"}},{"kind":"Field","name":{"kind":"Name","value":"pillBgColor"}},{"kind":"Field","name":{"kind":"Name","value":"conditions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionConditionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"actions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionActionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<CreatePromotionRuleMutation, CreatePromotionRuleMutationVariables>;
export const UpdatePromotionRuleDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"UpdatePromotionRule"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"input"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"UpdatePromotionRuleInput"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"updatePromotionRule"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"input"},"value":{"kind":"Variable","name":{"kind":"Name","value":"input"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionRuleFields"}}]}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionConditionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCondition"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionActionFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionAction"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"type"}},{"kind":"Field","name":{"kind":"Name","value":"params"}},{"kind":"Field","name":{"kind":"Name","value":"paramsVersion"}},{"kind":"Field","name":{"kind":"Name","value":"sortOrder"}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionRuleFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionRule"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"name"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"publicLabel"}},{"kind":"Field","name":{"kind":"Name","value":"channelId"}},{"kind":"Field","name":{"kind":"Name","value":"requiresCode"}},{"kind":"Field","name":{"kind":"Name","value":"priority"}},{"kind":"Field","name":{"kind":"Name","value":"stopAfterApply"}},{"kind":"Field","name":{"kind":"Name","value":"exclusivityGroup"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"scheduleJson"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"labelMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"bannerMediaId"}},{"kind":"Field","name":{"kind":"Name","value":"pillText"}},{"kind":"Field","name":{"kind":"Name","value":"pillTextColor"}},{"kind":"Field","name":{"kind":"Name","value":"pillBgColor"}},{"kind":"Field","name":{"kind":"Name","value":"conditions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionConditionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"actions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionActionFields"}}]}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<UpdatePromotionRuleMutation, UpdatePromotionRuleMutationVariables>;
export const DeletePromotionRuleDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"DeletePromotionRule"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"id"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"deletePromotionRule"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"id"},"value":{"kind":"Variable","name":{"kind":"Name","value":"id"}}}]}]}}]} as unknown as DocumentNode<DeletePromotionRuleMutation, DeletePromotionRuleMutationVariables>;
export const ReorderPromotionRulesDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"ReorderPromotionRules"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"ruleIds"}},"type":{"kind":"NonNullType","type":{"kind":"ListType","type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"reorderPromotionRules"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"ruleIds"},"value":{"kind":"Variable","name":{"kind":"Name","value":"ruleIds"}}}]}]}}]} as unknown as DocumentNode<ReorderPromotionRulesMutation, ReorderPromotionRulesMutationVariables>;
export const PromotionsHubDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionsHub"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"start"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Time"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"end"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Time"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionRules"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"limit"},"value":{"kind":"IntValue","value":"500"}},{"kind":"Argument","name":{"kind":"Name","value":"offset"},"value":{"kind":"IntValue","value":"0"}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"items"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"name"}},{"kind":"Field","name":{"kind":"Name","value":"channelId"}},{"kind":"Field","name":{"kind":"Name","value":"priority"}},{"kind":"Field","name":{"kind":"Name","value":"requiresCode"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"stopAfterApply"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"actions"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"type"}}]}}]}},{"kind":"Field","name":{"kind":"Name","value":"totalCount"}}]}},{"kind":"Field","name":{"kind":"Name","value":"promotionAnalyticsTotals"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"start"},"value":{"kind":"Variable","name":{"kind":"Name","value":"start"}}},{"kind":"Argument","name":{"kind":"Name","value":"end"},"value":{"kind":"Variable","name":{"kind":"Name","value":"end"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"redemptionCount"}},{"kind":"Field","name":{"kind":"Name","value":"discountTotalCents"}},{"kind":"Field","name":{"kind":"Name","value":"uniqueCustomers"}}]}},{"kind":"Field","name":{"kind":"Name","value":"promotionAnalytics"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"start"},"value":{"kind":"Variable","name":{"kind":"Name","value":"start"}}},{"kind":"Argument","name":{"kind":"Name","value":"end"},"value":{"kind":"Variable","name":{"kind":"Name","value":"end"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"redemptionCount"}},{"kind":"Field","name":{"kind":"Name","value":"discountTotalCents"}},{"kind":"Field","name":{"kind":"Name","value":"uniqueCustomers"}},{"kind":"Field","name":{"kind":"Name","value":"orderRevenueCents"}}]}},{"kind":"Field","name":{"kind":"Name","value":"promotionAnalyticsDaily"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"start"},"value":{"kind":"Variable","name":{"kind":"Name","value":"start"}}},{"kind":"Argument","name":{"kind":"Name","value":"end"},"value":{"kind":"Variable","name":{"kind":"Name","value":"end"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"date"}},{"kind":"Field","name":{"kind":"Name","value":"redemptionCount"}},{"kind":"Field","name":{"kind":"Name","value":"discountTotalCents"}}]}}]}}]} as unknown as DocumentNode<PromotionsHubQuery, PromotionsHubQueryVariables>;
export const PromotionDetailAnalyticsDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionDetailAnalytics"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"start"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Time"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"end"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Time"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"ruleId"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionAnalytics"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"start"},"value":{"kind":"Variable","name":{"kind":"Name","value":"start"}}},{"kind":"Argument","name":{"kind":"Name","value":"end"},"value":{"kind":"Variable","name":{"kind":"Name","value":"end"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"redemptionCount"}},{"kind":"Field","name":{"kind":"Name","value":"discountTotalCents"}},{"kind":"Field","name":{"kind":"Name","value":"uniqueCustomers"}},{"kind":"Field","name":{"kind":"Name","value":"orderRevenueCents"}}]}},{"kind":"Field","name":{"kind":"Name","value":"promotionAnalyticsDaily"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"start"},"value":{"kind":"Variable","name":{"kind":"Name","value":"start"}}},{"kind":"Argument","name":{"kind":"Name","value":"end"},"value":{"kind":"Variable","name":{"kind":"Name","value":"end"}}},{"kind":"Argument","name":{"kind":"Name","value":"ruleId"},"value":{"kind":"Variable","name":{"kind":"Name","value":"ruleId"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"date"}},{"kind":"Field","name":{"kind":"Name","value":"redemptionCount"}},{"kind":"Field","name":{"kind":"Name","value":"discountTotalCents"}}]}}]}}]} as unknown as DocumentNode<PromotionDetailAnalyticsQuery, PromotionDetailAnalyticsQueryVariables>;
export const SimulatePromotionDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"SimulatePromotion"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"input"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionSimulationInput"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"simulatePromotion"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"input"},"value":{"kind":"Variable","name":{"kind":"Name","value":"input"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"appliedRuleIds"}},{"kind":"Field","name":{"kind":"Name","value":"subtotalDiscountCents"}},{"kind":"Field","name":{"kind":"Name","value":"freeShipping"}},{"kind":"Field","name":{"kind":"Name","value":"trace"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"ruleSlug"}},{"kind":"Field","name":{"kind":"Name","value":"priority"}},{"kind":"Field","name":{"kind":"Name","value":"matched"}},{"kind":"Field","name":{"kind":"Name","value":"skipReason"}},{"kind":"Field","name":{"kind":"Name","value":"discountCents"}},{"kind":"Field","name":{"kind":"Name","value":"stopAfterApply"}}]}}]}}]}}]} as unknown as DocumentNode<SimulatePromotionQuery, SimulatePromotionQueryVariables>;
export const UpsertPromotionRuleContentDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"UpsertPromotionRuleContent"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"input"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"UpsertPromotionRuleContentInput"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"upsertPromotionRuleContent"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"input"},"value":{"kind":"Variable","name":{"kind":"Name","value":"input"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"locale"}},{"kind":"Field","name":{"kind":"Name","value":"label"}},{"kind":"Field","name":{"kind":"Name","value":"terms"}}]}}]}}]} as unknown as DocumentNode<UpsertPromotionRuleContentMutation, UpsertPromotionRuleContentMutationVariables>;
export const DeletePromotionRuleContentDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"DeletePromotionRuleContent"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"ruleId"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"locale"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"String"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"deletePromotionRuleContent"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"ruleId"},"value":{"kind":"Variable","name":{"kind":"Name","value":"ruleId"}}},{"kind":"Argument","name":{"kind":"Name","value":"locale"},"value":{"kind":"Variable","name":{"kind":"Name","value":"locale"}}}]}]}}]} as unknown as DocumentNode<DeletePromotionRuleContentMutation, DeletePromotionRuleContentMutationVariables>;
export const GeneratePromotionCodesDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"GeneratePromotionCodes"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"ruleId"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"pattern"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"String"}}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"count"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"Int"}}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"prefix"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"String"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"suffix"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"String"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"generatePromotionCodes"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"ruleId"},"value":{"kind":"Variable","name":{"kind":"Name","value":"ruleId"}}},{"kind":"Argument","name":{"kind":"Name","value":"pattern"},"value":{"kind":"Variable","name":{"kind":"Name","value":"pattern"}}},{"kind":"Argument","name":{"kind":"Name","value":"count"},"value":{"kind":"Variable","name":{"kind":"Name","value":"count"}}},{"kind":"Argument","name":{"kind":"Name","value":"prefix"},"value":{"kind":"Variable","name":{"kind":"Name","value":"prefix"}}},{"kind":"Argument","name":{"kind":"Name","value":"suffix"},"value":{"kind":"Variable","name":{"kind":"Name","value":"suffix"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionCodeFields"}}]}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionCodeFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCode"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"code"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"restrictedToEmail"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<GeneratePromotionCodesMutation, GeneratePromotionCodesMutationVariables>;
export const UpdatePromotionCodeDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"UpdatePromotionCode"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"input"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"UpdatePromotionCodeInput"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"updatePromotionCode"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"input"},"value":{"kind":"Variable","name":{"kind":"Name","value":"input"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"FragmentSpread","name":{"kind":"Name","value":"PromotionCodeFields"}}]}}]}},{"kind":"FragmentDefinition","name":{"kind":"Name","value":"PromotionCodeFields"},"typeCondition":{"kind":"NamedType","name":{"kind":"Name","value":"PromotionCode"}},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"ruleId"}},{"kind":"Field","name":{"kind":"Name","value":"code"}},{"kind":"Field","name":{"kind":"Name","value":"maxUses"}},{"kind":"Field","name":{"kind":"Name","value":"perCustomerLimit"}},{"kind":"Field","name":{"kind":"Name","value":"validFrom"}},{"kind":"Field","name":{"kind":"Name","value":"validTo"}},{"kind":"Field","name":{"kind":"Name","value":"restrictedToEmail"}},{"kind":"Field","name":{"kind":"Name","value":"usedCount"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"createdAt"}},{"kind":"Field","name":{"kind":"Name","value":"updatedAt"}}]}}]} as unknown as DocumentNode<UpdatePromotionCodeMutation, UpdatePromotionCodeMutationVariables>;
export const DeletePromotionCodeDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"mutation","name":{"kind":"Name","value":"DeletePromotionCode"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"id"}},"type":{"kind":"NonNullType","type":{"kind":"NamedType","name":{"kind":"Name","value":"ID"}}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"deletePromotionCode"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"id"},"value":{"kind":"Variable","name":{"kind":"Name","value":"id"}}}]}]}}]} as unknown as DocumentNode<DeletePromotionCodeMutation, DeletePromotionCodeMutationVariables>;
export const PromotionTotalsDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"PromotionTotals"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"start"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Time"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"end"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Time"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"promotionAnalyticsTotals"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"start"},"value":{"kind":"Variable","name":{"kind":"Name","value":"start"}}},{"kind":"Argument","name":{"kind":"Name","value":"end"},"value":{"kind":"Variable","name":{"kind":"Name","value":"end"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"redemptionCount"}},{"kind":"Field","name":{"kind":"Name","value":"discountTotalCents"}},{"kind":"Field","name":{"kind":"Name","value":"uniqueCustomers"}}]}}]}}]} as unknown as DocumentNode<PromotionTotalsQuery, PromotionTotalsQueryVariables>;
export const CustomerSegmentsListDocument = {"kind":"Document","definitions":[{"kind":"OperationDefinition","operation":"query","name":{"kind":"Name","value":"CustomerSegmentsList"},"variableDefinitions":[{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"limit"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Int"}}},{"kind":"VariableDefinition","variable":{"kind":"Variable","name":{"kind":"Name","value":"offset"}},"type":{"kind":"NamedType","name":{"kind":"Name","value":"Int"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"customerSegments"},"arguments":[{"kind":"Argument","name":{"kind":"Name","value":"limit"},"value":{"kind":"Variable","name":{"kind":"Name","value":"limit"}}},{"kind":"Argument","name":{"kind":"Name","value":"offset"},"value":{"kind":"Variable","name":{"kind":"Name","value":"offset"}}}],"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"items"},"selectionSet":{"kind":"SelectionSet","selections":[{"kind":"Field","name":{"kind":"Name","value":"id"}},{"kind":"Field","name":{"kind":"Name","value":"slug"}},{"kind":"Field","name":{"kind":"Name","value":"name"}},{"kind":"Field","name":{"kind":"Name","value":"description"}},{"kind":"Field","name":{"kind":"Name","value":"isActive"}},{"kind":"Field","name":{"kind":"Name","value":"memberCount"}}]}},{"kind":"Field","name":{"kind":"Name","value":"totalCount"}}]}}]}}]} as unknown as DocumentNode<CustomerSegmentsListQuery, CustomerSegmentsListQueryVariables>;