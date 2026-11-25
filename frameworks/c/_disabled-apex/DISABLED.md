# Apex adapter disabled

The pinned upstream Apex API (v1.3.1) exposes method, path, route parameter and body on `apex_req_t`, but has no public query-string or request-header accessors. The benchmark contract requires both `/query` and `/headers` (including `X-Echo-Id`). The previous adapter accessed non-existent members/functions (`query`, `query_len`, `apex_req_header`) and therefore could not compile.

This directory is intentionally excluded from discovery until Apex exposes those request APIs. Returning empty query/header values would compile but produce invalid benchmark results, so it is not used as a workaround.
