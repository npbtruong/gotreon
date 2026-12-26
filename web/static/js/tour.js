// The overview tour of an area (#tour) and the guide of a page (#guide). The server renders
// the steps (templates/partials/tour.html); this file shows them one at a time, next to the
// part of the page they describe.
(() => {
  "use strict";
  const GAP = 14, EDGE = 16, PAD = 6, ASKED = "#take-tour";
  const closed = new Set(); // tours ended since the last full page load
  let box = null, steps = [], at = 0; // the tour being shown

  const isOpen = () => !!box?.isConnected && box.open;
  const isShown = (el) => el.getClientRects().length > 0;
  function targetOf(step) {
    for (const selector of (step.dataset.at || "").split(", ").filter(Boolean)) {
      const el = [...document.querySelectorAll(selector)].find(isShown);
      if (el) return el;
    }
    return null;
  }

  // A step about something that is not on the page now would only confuse. The first one
  // is about the page or the area itself and stays.
  const stepsOf = (el) => [...el.querySelectorAll(".tour-step")].filter((step, i) => !i || !step.dataset.at || targetOf(step));

  function start(next) {
    if (!next || document.querySelector("dialog[open]")) return;
    box = next;
    steps = stepsOf(box);
    box.addEventListener("close", end, { once: true });
    box.showModal();
    show(0);
    follow();
  }

  function show(n) {
    if (!steps[n]) return;
    at = n;
    const last = n === steps.length - 1, target = targetOf(steps[n]);
    box.querySelectorAll(".tour-step").forEach((step) => {
      step.hidden = step !== steps[n];
      if (step.hidden) step.removeAttribute("id");
      else step.id = "tour-now";
    });
    box.setAttribute("aria-describedby", "tour-now");
    box.querySelector("[data-tour-count]").textContent = steps.length > 1 ? `${n + 1}/${steps.length}` : "";
    box.querySelectorAll("[data-tour-do]").forEach((button) => {
      const kind = button.dataset.tourDo;
      button.hidden = kind === "back" ? n === 0 : kind === "next" ? last : "tourLast" in button.dataset !== last;
    });
    // on a phone the menu is a drawer that has to be open to point at its links
    document.querySelector("[data-shell]")?.classList.toggle("open", !!target?.closest(".sidebar"));
    // in the middle of the screen there is room for the card above or below
    target?.scrollIntoView({ block: target.closest("main") && target.offsetHeight < innerHeight / 2 ? "center" : "nearest" });
    box.querySelector("[data-tour-do]:is([data-tour-do=next], [data-tour-last]):not([hidden])").focus();
    place();
  }

  // The page may scroll, resize or slide its menu in while a step is shown.
  function follow() {
    if (!isOpen()) return;
    place();
    requestAnimationFrame(follow);
  }

  function place() {
    const spot = box.querySelector(".tour-spot"), card = box.querySelector(".tour-card"), target = targetOf(steps[at]);
    const W = box.clientWidth, H = box.clientHeight, w = card.offsetWidth, h = card.offsetHeight;
    const move = (el, style) => { for (const k in style) el.style[k] = `${Math.round(style[k])}px`; };
    box.classList.toggle("tour-center", !target);
    if (!target) {
      move(spot, { left: W / 2, top: H / 2, width: 0, height: 0 });
      move(card, { left: (W - w) / 2, top: (H - h) / 2 });
      return;
    }
    const r = target.getBoundingClientRect();
    const left = Math.max(r.left - PAD, 4), top = Math.max(r.top - PAD, 4), right = Math.min(r.right + PAD, W - 4), bottom = Math.min(r.bottom + PAD, H - 4);
    move(spot, { left, top, width: Math.max(0, right - left), height: Math.max(0, bottom - top) });
    const x = Math.max(EDGE, Math.min(left, W - w - EDGE)), y = Math.max(EDGE, Math.min(top, H - h - EDGE));
    const beside = { left: right + GAP, top: y, fits: right + GAP + w <= W - EDGE };
    const below = { left: x, top: bottom + GAP, fits: bottom + GAP + h <= H - EDGE };
    const above = { left: x, top: top - GAP - h, fits: top - GAP - h >= EDGE };
    const order = target.closest(".sidebar") ? [beside, below, above] : [below, above, beside];
    const pick = order.find((o) => o.fits) || { left: (W - w) / 2, top: H - h - EDGE };
    move(card, { left: pick.left, top: pick.top });
  }

  // Finishing, skipping and Escape all count as seen. The next page may already be there
  // when the event arrives, so the tour that ended is the one it names. A page guide never
  // starts by itself and has no name: there is nothing to remember.
  function end(e) {
    const { tour, keep } = e.currentTarget.dataset;
    if (!isOpen()) document.querySelector("[data-shell]")?.classList.remove("open");
    if (!tour) return;
    closed.add(tour);
    if (keep === "browser") localStorage.setItem(`tour-${tour}`, "1");
    if (keep === "account") navigator.sendBeacon(`/settings/tours/${tour}`);
  }

  const isDue = ({ dataset: { tour, keep, auto } }) => auto !== undefined && !closed.has(tour) && !(keep === "browser" && localStorage.getItem(`tour-${tour}`));

  const actions = { guide: () => start(document.getElementById("guide")), next: () => show(at + 1), back: () => show(at - 1), end: () => box.close() };
  document.addEventListener("click", (e) => {
    const button = e.target.closest?.("[data-tour-do]");
    if (button) actions[button.dataset.tourDo]();
  });
  document.addEventListener("keydown", (e) => {
    if (!isOpen()) return;
    if (e.key === "ArrowRight") show(at + 1);
    if (e.key === "ArrowLeft") show(at - 1);
  });

  // htmx:load fires for the first page and for every page a boosted link brings in. A link
  // that asks for the tour ends in ASKED; a reload must not ask again.
  document.addEventListener("htmx:load", (e) => {
    const tour = document.getElementById("tour");
    if (!tour || !e.detail.elt.contains(tour)) return;
    const asked = location.hash === ASKED;
    if (asked) {
      history.replaceState(history.state, "", location.pathname + location.search);
      scrollTo({ top: 0, behavior: "instant" }); // the link is at the bottom of the last page
    }
    if (asked || isDue(tour)) start(tour);
  });
})();
