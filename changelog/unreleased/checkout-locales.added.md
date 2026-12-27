- **Delivery options, shipping methods and payment methods can be translated.** Each has a **Translations** dialog
  where it is edited once its channel sells in more than one language, and the storefront API answers in the
  request's locale: the locale's translation, else its language's, else the name on the row. A payment method's
  translation carries its "how to pay" instructions. Admin API: `deliveryOptionTranslations`,
  `shippingMethodTranslations`, `paymentMethodTranslations` and their `save…Translations` mutations. The built-in
  default options a channel offers before saving its own are worded in English and German.
- **Invoices, packing slips and credit memos print in the order's language** - English and German built in, English
  for any other unless a document renderer plugin takes over. German documents use a decimal comma and
  `DD.MM.YYYY` dates.
