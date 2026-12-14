"use strict";

const nav = document.querySelector("#nav");
const menu = document.querySelector(".burger");
const navLinks = [...nav.querySelectorAll('a[href^="#"]')];
const sections = navLinks.map(link => document.querySelector(link.hash));
const header = document.querySelector("header");

function toggleMenu(open) {
  nav.classList.toggle("open", open);
  menu.setAttribute("aria-expanded", String(open));
}

menu.addEventListener("click", () => toggleMenu(!nav.classList.contains("open")));
document.addEventListener("click", event => {
  if (!menu.contains(event.target)) toggleMenu(false);
});
document.addEventListener("keydown", event => {
  if (event.key === "Escape" && nav.classList.contains("open")) {
    toggleMenu(false);
    menu.focus();
  }
});

function markSection() {
  const threshold = header.offsetHeight + 70;
  const bottom = window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 2;
  let active = 0;
  sections.forEach((section, index) => {
    if (bottom || section.getBoundingClientRect().top <= threshold) active = index;
  });
  navLinks.forEach((link, index) => {
    if (index === active) link.setAttribute("aria-current", "location");
    else link.removeAttribute("aria-current");
  });
}
let pending = false;
window.addEventListener("scroll", () => {
  if (!pending) requestAnimationFrame(() => { pending = false; markSection(); });
  pending = true;
}, { passive:true });
window.addEventListener("resize", markSection);
markSection();

function choose(button) {
  const root = button.closest("[data-switcher]");
  root.querySelectorAll("[data-choice]").forEach(option => {
    option.setAttribute("aria-pressed", String(option === button));
  });
  root.querySelectorAll("[data-panel]").forEach(panel => {
    panel.hidden = panel.dataset.panel !== button.dataset.choice;
  });
}
document.querySelectorAll("[data-choice]").forEach(button => {
  button.addEventListener("click", () => choose(button));
});
document.querySelectorAll("[data-os]").forEach(link => {
  link.addEventListener("click", () => {
    choose(document.querySelector('.systems [data-choice="' + link.dataset.os + '"]'));
  });
});

function showDeployment() {
  if (location.hash === "#docker-deploy") choose(document.querySelector('.systems [data-choice="docker"]'));
}
window.addEventListener("hashchange", showDeployment);
showDeployment();

document.querySelectorAll(".copy").forEach(copy => {
  const label = copy.textContent;
  const command = copy.closest(".terminal").querySelector("code");
  let resetCopy;
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(command.textContent);
      copy.textContent = "已复制";
    } catch {
      const range = document.createRange();
      range.selectNodeContents(command);
      const selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      copy.textContent = "请手动复制";
    }
    clearTimeout(resetCopy);
    resetCopy = setTimeout(() => { copy.textContent = label; }, 2500);
  });
});

const zoom = document.querySelector("#zoom");
const gallery = document.querySelector("#gallery");
const video = gallery.querySelector("video");
const fallback = gallery.querySelector(".fallback");
const clips = [...gallery.querySelectorAll("[data-clip]")];

function playClip(clip) {
  clips.forEach(item => item.setAttribute("aria-pressed", String(item === clip)));
  gallery.querySelector("p").textContent = clip.dataset.summary;
  fallback.hidden = true;
  video.poster = clip.querySelector("img").src;
  video.setAttribute("aria-label", clip.querySelector("strong").textContent);
  const source = "assets/demo-" + clip.dataset.clip + ".mp4";
  fallback.href = source;
  video.src = source;
  // Browsers may require a second tap. Keep native playback controls available.
  video.play().catch(() => {});
}
video.addEventListener("error", () => { fallback.hidden = false; });
clips.forEach(clip => clip.addEventListener("click", () => playClip(clip)));
document.querySelectorAll("[data-video]").forEach(link => {
  link.addEventListener("click", event => {
    if (!gallery.showModal) return;
    event.preventDefault();
    gallery.showModal();
    playClip(clips.find(clip => clip.dataset.clip === link.dataset.video));
  });
});
gallery.addEventListener("close", () => {
  video.pause();
  video.removeAttribute("src");
  video.load();
});
document.querySelectorAll(".preview a").forEach(link => {
  link.addEventListener("click", event => {
    if (!zoom.showModal) return;
    event.preventDefault();
    const image = zoom.querySelector("img");
    image.src = link.href;
    image.alt = link.querySelector("img").alt;
    zoom.showModal();
  });
});
[gallery, zoom].forEach(dialog => {
  dialog.querySelector(".close").addEventListener("click", () => dialog.close());
  dialog.addEventListener("click", event => {
    if (event.target === dialog) dialog.close();
  });
});
