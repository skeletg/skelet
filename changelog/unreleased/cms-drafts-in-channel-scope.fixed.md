- **The CMS page list shows drafts with a channel selected.** Under a channel the dashboard's list returned only
  pages published both globally and on that channel, whatever `CMSPageFilter.onlyPublished` said, so a draft could
  only be found with every channel selected. `cmsPages` and `cmsPageCount` now return every page listed on the
  channel in any state, together with the pages no channel lists yet, and honour `workflowState` there too. The
  storefront's list is unchanged.
