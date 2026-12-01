# Landing page for example.org

Static page (no scripts, no external requests) so that web filters see a normal, categorizable site on the apex
domain. Host it separately from dropbridge, so it is up whenever a vendor crawls it, e.g. Cloudflare Pages:

1. Cloudflare dashboard > Compute > Workers & Pages > Create application > "Upload your static files" (or the "Continue to
   Pages" legacy link) > upload the files in this folder.
2. In the project > Settings > Domains & Routes (Custom domains) > add `example.org` (the zone is already on Cloudflare; this adds the
   apex record automatically and leaves the MX records for Google Workspace untouched). Use the apex, NOT `files.`: that
   name belongs to the dropbridge tunnel. Optionally also `www`.
3. Check `https://example.org/` in a private window, then submit the domain for review:
   - FortiGuard: https://www.fortiguard.com/webfilter  (suggest "Business" or "Information Technology")
   - Cisco Talos: https://talosintelligence.com/reputation_center
   - Palo Alto: https://urlfiltering.paloaltonetworks.com  (suggest "Business and Economy")
   - Zscaler: https://zulu.zscaler.com/
   - Broadcom/Symantec: https://sitereview.bluecoat.com
   Also submit `files.example.org`; vendors often categorize subdomains separately.
4. Ask the customer which vendor their proxy uses and prioritize that one. Reviews take from hours to several days.

Review the wording first: the privacy page describes the service as it behaves today (activity log, one session
cookie, no analytics) and says files are removed when an exchange ends, which is your operating practice, not
something the software enforces.
