// Browser behaviour of Gotreon. Everything is progressive: pages work as plain
// links and forms, and this file adds uploads, live updates and small comforts.
(() => {
  "use strict";
  const $ = (s, root = document) => root.querySelector(s);
  const $$ = (s, root = document) => [...root.querySelectorAll(s)];
  const text = (key) => T[document.documentElement.lang === "en" ? "en" : "vi"][key];
  const T = {
    vi: { copied: "Đã sao chép", upload: "Không tải được tệp. Hãy thử lại.", offline: "Mất kết nối. Hãy thử lại.", started: "Đã mở, hãy tải lại trang", leave: "Bạn có thay đổi chưa lưu. Rời trang?", uploading: "Đang tải tệp lên, hãy chờ một chút.", d: "ngày" },
    en: { copied: "Copied", upload: "The file could not be uploaded. Try again.", offline: "Connection lost. Try again.", started: "It is open now, reload the page", leave: "You have unsaved changes. Leave the page?", uploading: "Files are still uploading, please wait.", d: "d" },
  };
  const svg = (name) => {
    const base = $("use")?.getAttribute("href").split("#")[0] || "/static/img/icons.svg";
    return `<svg class="icon" aria-hidden="true"><use href="${base}#${name}"/></svg>`;
  };

  // --- Toasts ------------------------------------------------------------
  function toast(kind, message) {
    const el = document.createElement("div");
    el.className = `toast ${kind}`;
    el.innerHTML = `${svg(kind === "success" ? "circle-check" : kind === "error" ? "triangle-alert" : "info")}<span></span><button type="button" class="btn-x" data-dismiss aria-label="OK">${svg("x")}</button>`;
    $("span", el).textContent = message;
    const open = $("dialog[open]"); // a modal dialog covers everything outside it
    let box = $("#toasts");
    if (open) box = $(".toasts", open) || open.appendChild(Object.assign(document.createElement("div"), { className: "toasts" }));
    box?.append(el);
    fade(el);
  }
  const fade = (el) => setTimeout(() => el.remove(), 6000);

  document.addEventListener("toast", (e) => {
    const { kind, text: message, field } = e.detail;
    toast(kind, message);
    const form = e.target.closest?.("form") || document;
    if (field) markInvalid(form.querySelector(`[name="${CSS.escape(field)}"]:not([type=hidden])`), message);
  });

  function markInvalid(input, message) {
    if (!input) return;
    input.setAttribute("aria-invalid", "true");
    const note = Object.assign(document.createElement("small"), { className: "field-error", textContent: message, id: `err-${input.name}` });
    $(`#${CSS.escape(note.id)}`)?.remove();
    (input.closest(".input-group, .input-row") || input).after(note);
    input.setAttribute("aria-describedby", note.id);
    input.focus();
  }
  document.addEventListener("input", (e) => {
    if (e.target.getAttribute?.("aria-invalid")) {
      e.target.removeAttribute("aria-invalid");
      $(`#${CSS.escape(`err-${e.target.name}`)}`)?.remove();
    }
  });

  // --- Dialogs -----------------------------------------------------------
  async function openModal(url) {
    const modal = $("#modal"), body = $("#modal-body");
    body.innerHTML = '<div class="skeleton-list"><span class="skeleton"></span><span class="skeleton"></span></div>';
    modal.showModal();
    await htmx.ajax("GET", url, { target: body, swap: "innerHTML" });
  }
  function ask(message, ok, danger = true) {
    const dialog = $("#confirm"), button = $("#confirm-ok");
    $("#confirm-text").textContent = message;
    button.className = danger ? "btn btn-danger" : "btn";
    button.onclick = () => { dialog.close(); ok(); };
    dialog.showModal();
  }
  // htmx requests ask first when their trigger carries data-confirm
  document.addEventListener("htmx:confirm", (e) => {
    const from = e.detail.triggeringEvent?.submitter?.dataset.confirm || e.detail.elt.dataset?.confirm;
    if (!from) return;
    e.preventDefault();
    ask(from, () => e.detail.issueRequest(true));
  });

  // --- Clicks ------------------------------------------------------------
  const actions = {
    dismiss: (el) => el.closest(".toast")?.remove(),
    close: (el) => el.closest("dialog")?.close(),
    modal: (el) => openModal(el.dataset.modal),
    dialog: (el) => $(`#${el.dataset.dialog}`)?.showModal(),
    toggle: (el) => {
      const target = document.getElementById(el.dataset.toggle);
      if (!target) return;
      target.hidden = !target.hidden;
      if (!target.hidden) $("textarea, input:not([type=hidden])", target)?.focus();
    },
    remove: (el) => { const form = el.closest("form"); el.closest("[data-item]").remove(); form?.dispatchEvent(new Event("change", { bubbles: true })); },
    copy: async (el) => { await navigator.clipboard.writeText(el.dataset.copy || $(el.dataset.copyFrom).value); toast("success", text("copied")); },
    share: async (el) => {
      const url = new URL(el.dataset.share, location.origin).href;
      if (navigator.share && matchMedia("(pointer:coarse)").matches) { try { await navigator.share({ title: el.dataset.title, url }); } catch { /* closed by the user */ } return; }
      await navigator.clipboard.writeText(url);
      toast("success", text("copied"));
    },
    sideToggle: () => $("[data-shell]")?.classList.toggle("open"),
    fillCard: (el) => { const f = el.closest("form"); f.elements.card.value = el.dataset.fillCard; f.elements.cvc.value = "123"; },
    reply: (el) => {
      const form = $("[data-composer]");
      form.elements.reply.value = el.dataset.reply;
      const bar = $("[data-replying]", form);
      bar.hidden = false;
      $("span", bar).textContent = el.dataset.replyName;
      form.elements.body.focus();
    },
    replyCancel: (el) => { const form = el.closest("form"); form.elements.reply.value = ""; $("[data-replying]", form).hidden = true; },
    addRow: (el) => {
      const list = $(el.dataset.addRow), row = list.lastElementChild.cloneNode(true);
      $$("input", row).forEach((i) => { i.value = ""; });
      list.append(row);
      $("input", row)?.focus();
    },
    dropRow: (el) => { const row = el.closest("[data-row]"); if (row.parentElement.children.length > 1) row.remove(); else $$("input", row).forEach((i) => { i.value = ""; }); },
    checkAll: (el) => $$(`input[name="${el.dataset.checkAll}"]`, el.closest("form")).forEach((i) => { i.checked = el.checked; }),
    pick: (el) => {
      const list = $(`[data-upload*="name=${el.dataset.pick}"] [data-list]`);
      htmx.ajax("GET", el.dataset.url, { target: list, swap: list.closest("[data-single]") ? "innerHTML" : "beforeend" }).then(() => el.closest("dialog").close());
    },
    dismissNews: (el) => { const bar = el.closest("[data-news]"); localStorage.setItem(`news-${bar.dataset.news}`, "1"); bar.remove(); },
    print: () => window.print(),
  };
  const selector = Object.keys(actions).map((k) => `[data-${k.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)}]`).join(",");
  document.addEventListener("click", (e) => {
    $$("details[data-menu][open]").forEach((d) => { if (!d.contains(e.target) || (e.target.closest("a, button") && !e.target.closest("summary"))) d.open = false; });
    const shell = $("[data-shell].open");
    if (shell && !e.target.closest(".sidebar, [data-side-toggle], .tour")) shell.classList.remove("open"); // a tour opens and closes it by itself
    if (e.target.matches("dialog:not(.tour)")) e.target.close();
    const el = e.target.closest(selector);
    if (!el) return;
    for (const name in actions) if (name in el.dataset) { if (el.type !== "checkbox") e.preventDefault(); actions[name](el); return; }
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") $$("details[data-menu][open]").forEach((d) => { d.open = false; $("summary", d).focus(); });
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && e.target.matches("[data-enter]")) { e.preventDefault(); e.target.form.requestSubmit(); }
  });

  // --- Forms -------------------------------------------------------------
  // data-show-when="field=a|b" hides a block and disables its fields
  function conditions(form) {
    $$("[data-show-when]", form).forEach((el) => {
      const [name, values] = el.dataset.showWhen.split("=");
      const inputs = $$(`[name="${name}"]`, form);
      const now = inputs.length > 1 || inputs[0]?.type === "radio" ? inputs.find((i) => i.checked)?.value : inputs[0]?.type === "checkbox" ? String(inputs[0].checked) : inputs[0]?.value;
      const show = values.split("|").includes(now ?? "");
      el.hidden = !show;
      if (el.matches("fieldset")) el.disabled = !show;
    });
  }
  document.addEventListener("change", (e) => {
    const form = e.target.form;
    if (form) conditions(form);
    if (e.target.matches("[data-autosubmit]")) form.requestSubmit();
    if (e.target.matches("[data-speed]")) $("audio", e.target.closest(".audio-player")).playbackRate = Number(e.target.value);
  });
  const dirty = new Set();
  document.addEventListener("input", (e) => {
    const form = e.target.closest?.("form[data-guard]");
    if (form) dirty.add(form);
    if (e.target.matches?.("[data-autosize]")) autosize(e.target);
    if (e.target.closest?.("[data-calc]")) calculate(e.target.closest("[data-calc]"));
    const out = e.target.dataset?.output && $(e.target.dataset.output);
    if (out) out.textContent = e.target.value;
  });
  document.addEventListener("trix-change", (e) => { const form = e.target.closest("form[data-guard]"); if (form && e.target.dataset.ready) dirty.add(form); });
  document.addEventListener("submit", (e) => {
    if ($(".upload-item.pending", e.target)) { e.preventDefault(); e.stopImmediatePropagation(); toast("info", text("uploading")); return; }
    dirty.delete(e.target);
    e.target.classList.add("is-busy");
    setTimeout(() => e.target.classList.remove("is-busy"), 8000);
  }, true);
  window.addEventListener("beforeunload", (e) => { if ([...dirty].some((f) => f.isConnected)) e.preventDefault(); });
  const autosize = (el) => { el.style.height = "auto"; el.style.height = `${el.scrollHeight + 2}px`; };

  // fee calculator on the pricing page
  function calculate(box) {
    const members = Number($("[name=members]", box).value), price = Number($("[name=price]", box).value), share = Number($("[name=share]", box).value) / 100;
    const paid = Math.round(members * share), gross = paid * price;
    const fee = gross * Number(box.dataset.fee) / 10000, processing = gross * Number(box.dataset.processing) / 10000 + paid * Number(box.dataset.fixed) / 100;
    const usd = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
    const set = (k, v) => { $(`[data-out=${k}]`, box).textContent = v; };
    set("paid", paid); set("gross", usd.format(gross)); set("fee", usd.format(fee)); set("processing", usd.format(processing)); set("net", usd.format(Math.max(0, gross - fee - processing)));
  }

  // --- Uploads -----------------------------------------------------------
  function upload(box, files) {
    const list = $("[data-list]", box), single = "single" in box.dataset;
    for (const file of single ? [files[0]] : files) {
      if (!file) continue;
      if (single) list.innerHTML = "";
      const item = document.createElement("div");
      item.className = "upload-item pending";
      item.innerHTML = '<span class="upload-name"><span></span><progress max="100" value="0"></progress></span>';
      $("span span", item).textContent = file.name;
      list.append(item);
      const body = new FormData();
      body.append("file", file);
      const xhr = new XMLHttpRequest();
      xhr.open("POST", box.dataset.upload);
      xhr.setRequestHeader("HX-Request", "true");
      xhr.upload.onprogress = (e) => { if (e.lengthComputable) $("progress", item).value = (e.loaded / e.total) * 100; };
      xhr.onerror = () => { item.remove(); toast("error", text("offline")); };
      xhr.onload = () => {
        if (xhr.status === 200) {
          item.outerHTML = xhr.responseText;
          const form = box.closest("form");
          if (form?.matches("[data-guard]")) dirty.add(form);
          box.dispatchEvent(new CustomEvent("uploaded", { bubbles: true }));
          return;
        }
        item.remove();
        let message = text("upload");
        try { message = JSON.parse(xhr.getResponseHeader("HX-Trigger")).toast.text; } catch { /* keep the general message */ }
        toast("error", message);
      };
      xhr.send(body);
    }
  }
  document.addEventListener("change", (e) => { const box = e.target.type === "file" && e.target.closest("[data-upload]"); if (box) { upload(box, [...e.target.files]); e.target.value = ""; } });
  for (const type of ["dragover", "dragleave", "drop"]) document.addEventListener(type, (e) => {
    const box = e.target.closest?.("[data-upload]");
    if (!box) return;
    e.preventDefault();
    box.classList.toggle("drag", type === "dragover");
    if (type === "drop") upload(box, [...e.dataTransfer.files]);
  });
  // the library page reloads its grid after an upload
  document.addEventListener("uploaded", (e) => { if ("reload" in e.target.dataset && !$(".pending", e.target)) location.reload(); });

  // --- Rich text ---------------------------------------------------------
  // Trix builds its toolbar right after this event, from the words of the page's language
  document.addEventListener("trix-before-initialize", (e) => { Object.assign(Trix.config.lang, JSON.parse(e.target.dataset.words || "{}")); });
  document.addEventListener("trix-file-accept", (e) => e.preventDefault());
  document.addEventListener("trix-initialize", (e) => { setTimeout(() => { e.target.dataset.ready = "1"; }, 0); });

  // --- Media progress ----------------------------------------------------
  const saved = new WeakMap();
  function saveProgress(el, force) {
    if (!el.dataset?.progress || !el.duration || !isFinite(el.duration) || !$("#badge-sync")) return;
    const now = Math.floor(el.currentTime);
    if (!force && Math.abs(now - (saved.get(el) ?? -99)) < 15) return;
    saved.set(el, now);
    navigator.sendBeacon(`/p/${el.dataset.progress}/progress`, new URLSearchParams({ seconds: now, total: Math.floor(el.duration) }));
  }
  document.addEventListener("timeupdate", (e) => saveProgress(e.target), true);
  document.addEventListener("pause", (e) => saveProgress(e.target, true), true);
  document.addEventListener("play", (e) => $$("audio, video").forEach((m) => { if (m !== e.target) m.pause(); }), true);
  document.addEventListener("loadedmetadata", (e) => { const at = Number(e.target.dataset?.start); if (at) e.target.currentTime = at; }, true);

  // --- Chart tooltips ----------------------------------------------------
  let tip;
  function showTip(e) {
    const el = e.target.closest?.("[data-tip]");
    if (!el) { tip?.remove(); tip = null; return; }
    tip ??= document.body.appendChild(Object.assign(document.createElement("div"), { className: "tooltip", role: "status" }));
    const [head, ...lines] = el.dataset.tip.split("|");
    tip.replaceChildren(Object.assign(document.createElement("b"), { textContent: head }), ...lines.map((l) => Object.assign(document.createElement("div"), { textContent: l })));
    const box = el.getBoundingClientRect(), x = e.clientX ?? box.left + box.width / 2, y = e.clientY ?? box.top + 40;
    tip.style.left = `${Math.min(x + 14, innerWidth - tip.offsetWidth - 8)}px`;
    tip.style.top = `${Math.max(8, y - tip.offsetHeight - 10)}px`;
  }
  document.addEventListener("pointermove", showTip);
  document.addEventListener("focusin", showTip);

  // --- Countdown ---------------------------------------------------------
  setInterval(() => $$("[data-countdown]").forEach((el) => {
    const left = Math.floor((new Date(el.dataset.countdown) - Date.now()) / 1000);
    if (left <= 0) { el.textContent = text("started"); el.removeAttribute("data-countdown"); return; }
    const pad = (n) => String(n).padStart(2, "0"), days = Math.floor(left / 86400);
    el.textContent = `${days ? `${days} ${text("d")} ` : ""}${pad(Math.floor(left / 3600) % 24)}:${pad(Math.floor(left / 60) % 60)}:${pad(left % 60)}`;
  }), 1000);

  // --- htmx glue ---------------------------------------------------------
  const nearEnd = (el) => el.scrollHeight - el.scrollTop - el.clientHeight < 160;
  let stick = false;
  function init(root) {
    $$("form", root).concat(root.matches?.("form") ? [root] : []).forEach(conditions);
    $$("[data-autosize]", root).forEach(autosize);
    $$("[data-calc]", root).forEach(calculate);
    $$("[data-toast]", root).forEach(fade);
    $$("[data-news]", root).forEach((bar) => { if (localStorage.getItem(`news-${bar.dataset.news}`)) bar.remove(); });
    $$(".thread-body", root).forEach((el) => { el.scrollTop = el.scrollHeight; });
    $(".sidebar [aria-current]", root)?.scrollIntoView({ block: "nearest" });
    const parent = root.closest?.("form");
    if (parent) conditions(parent);
  }
  document.addEventListener("htmx:load", (e) => {
    init(e.detail.elt);
    const total = $("[data-comment-count]"); // a comment that was just added
    if (total && e.detail.elt.matches?.(".comment") && e.detail.elt.closest("#comment-list")) total.textContent = Number(total.textContent.replace(/\D/g, "")) + 1;
  });
  document.addEventListener("htmx:beforeSwap", () => { const box = $(".thread-body"); stick = !!box && nearEnd(box); });
  document.addEventListener("htmx:afterSettle", (e) => { const box = $(".thread-body"); if (box && stick && box.contains(e.target)) box.scrollTop = box.scrollHeight; });
  document.addEventListener("htmx:afterRequest", (e) => {
    const { elt, successful, xhr } = e.detail;
    elt.classList?.remove("is-busy");
    if (!successful) { if (!xhr.status) toast("error", text("offline")); return; }
    if (elt.matches?.("form[data-reset]") && !xhr.getResponseHeader("HX-Trigger")?.includes('"error"')) {
      elt.reset();
      $$("[data-list]", elt).forEach((l) => { l.innerHTML = ""; });
      $$("[data-autosize]", elt).forEach(autosize);
      if (elt.elements.reply) actions.replyCancel(elt.elements.reply);
      if (elt.id.startsWith("reply-")) elt.hidden = true;
      if (elt.matches("[data-composer]")) { stick = true; htmx.trigger("#chat-tail", "refresh"); }
    }
  });
  // leaving a half-written form through a boosted link
  document.addEventListener("htmx:beforeRequest", (e) => {
    if (!e.detail.boosted) return;
    if (e.detail.elt.tagName === "A" && [...dirty].some((f) => f.isConnected)) {
      e.preventDefault();
      ask(text("leave"), () => { dirty.clear(); e.detail.elt.click(); });
      return;
    }
    $("#progress").className = "on";
  });
  document.addEventListener("htmx:afterOnLoad", (e) => { if (e.detail.boosted) { dirty.clear(); $("#progress").className = "done"; $("#modal")?.open && $("#modal").close(); } });
  document.addEventListener("DOMContentLoaded", () => { if (!window.htmx) init(document.body); });
})();
