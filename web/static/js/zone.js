// Tells the server the time zone of this device, so that it can write every time for
// its reader. Runs before the page is drawn.
(() => {
  "use strict";
  try {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const told = () => document.cookie.split("; ").includes("gt_zone=" + zone);
    if (!zone || told()) return;
    document.cookie = "gt_zone=" + zone + "; path=/; max-age=31536000; samesite=lax" + (location.protocol === "https:" ? "; secure" : "");
    // This page was written before the server knew the zone: load it once more, but only
    // when the clocks differ and the browser kept the cookie.
    const shown = document.documentElement.dataset.zone, now = new Date();
    const clock = (timeZone) => now.toLocaleString("en", { timeZone });
    if (shown && told() && clock(shown) !== clock(zone)) location.reload();
  } catch { /* an old browser or a sandbox: times stay in the zone of the platform */ }
})();
