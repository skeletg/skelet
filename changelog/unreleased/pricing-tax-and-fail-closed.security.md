- **A webhook's stored header values don't follow it to another host.** Custom headers
  usually carry the receiver's credentials and are never shown again, but an update that
  changed the address and left them alone delivered them to the new one - so anyone allowed
  to edit a webhook could read a token someone else had entered. Moving a webhook to a
  different scheme, host or port now needs each header's value entered again, or the headers
  removed (`WEBHOOK_HEADERS_NEED_REENTRY`).
