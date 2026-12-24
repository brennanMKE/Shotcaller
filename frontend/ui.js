// Small helpers for the page.
export const $ = (id) => document.getElementById(id);
export const describe = (error) => error?.message || String(error);

export function element(tag, properties = {}, ...children) {
  const e = Object.assign(document.createElement(tag), properties);
  e.append(...children);
  return e;
}

export function button(text, onClick, label) {
  const b = element("button", {type: "button", textContent: text});
  if (label) b.setAttribute("aria-label", label);
  b.addEventListener("click", onClick);
  return b;
}

// Gives the window the colors of a theme, light, dark or as the system has it.
// A theme that style.css doesn't know leaves the default colors.
export function paint({theme, appearance}) {
  Object.assign(document.documentElement.dataset, {theme, mode: appearance});
}

// Tells whether a list has stood still for a moment. A click just after it moved
// was meant for something else. moved() is called when the list changes; what
// moves it otherwise is noticed while it has anything in it.
export function steady(id) {
  let since = 0, place = "", frame = 0;
  const moved = () => { since = performance.now(); };
  const watch = () => {
    const {top, left} = $(id).getBoundingClientRect();
    if (place !== (place = `${top},${left}`)) moved();
    frame = $(id).firstChild ? requestAnimationFrame(watch) : 0;
  };
  return {
    moved() {
      moved();
      frame ||= requestAnimationFrame(watch);
    },
    ok: () => performance.now() - since >= 700,
  };
}

// Shows a message in a status line. kind is "error", "good" or empty.
export function report(id, text, kind = "") {
  const line = typeof id === "string" ? $(id) : id;
  line.textContent = text;
  line.toggleAttribute("data-error", kind === "error");
  line.toggleAttribute("data-good", kind === "good");
}

// Asks before something that can't be undone. Resolves to true or false.
export function confirm(question, yes) {
  const dialog = $("confirm");
  $("confirm-text").textContent = question;
  $("confirm-yes").textContent = yes;
  // Not the close event: it can come so late that it answers the next question.
  return new Promise((resolve) => {
    const answer = (yes) => {
      dialog.close();
      resolve(yes);
    };
    $("confirm-yes").onclick = () => answer(true);
    $("confirm-no").onclick = () => answer(false);
    dialog.oncancel = (event) => { // the Escape key
      event.preventDefault();
      answer(false);
    };
    dialog.showModal();
  });
}

export function show(view) {
  for (const id of ["talk", "history", "settings"]) $(id).hidden = id !== view;
  document.body.dataset.shown = view; // the bar has other buttons in Talk
  for (const b of document.querySelectorAll("nav button")) {
    if (b.dataset.view === view) b.setAttribute("aria-current", "page");
    else b.removeAttribute("aria-current");
  }
}
