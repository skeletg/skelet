- **The storefront API's query size limit is a setting.** **Storefront query size limit**
  (`general/security/storefront_query_complexity`) raises the cap of 300 fields per query for a project whose
  storefront asks for more, without patching core. It can't be set below 300, and a change takes effect within 15
  seconds.
