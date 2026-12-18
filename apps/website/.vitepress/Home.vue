<script setup lang="ts">
import { onUnmounted, ref } from 'vue';
import { withBase } from 'vitepress';

const installer = withBase('/install.sh');
const command = `(set -o pipefail && curl -fsSL https://kevinbonnoron.github.io${installer} | bash)`;
const snippet = ref<HTMLElement>();
const copyLabel = ref('Copy');
let reset: ReturnType<typeof setTimeout>;

async function copyCommand() {
  try {
    await navigator.clipboard.writeText(command);
    copyLabel.value = 'Copied';
  } catch {
    window.getSelection()?.selectAllChildren(snippet.value!);
    copyLabel.value = 'Copy manually';
  }
  clearTimeout(reset);
  reset = setTimeout(() => { copyLabel.value = 'Copy'; }, 2500);
}
onUnmounted(() => clearTimeout(reset));

const screens = [
  { id: 'album', label: 'Now playing', alt: 'Playing Cause from the album Starry Nights by Softspace' },
  { id: 'library', label: 'Library', alt: 'Albums and artists scanned from a local music folder' },
  { id: 'sources', label: 'Sources', alt: 'Local files and YouTube connected alongside other available sources' },
  { id: 'devices', label: 'Speakers', alt: 'A Sonos speaker in the living room and a Chromecast in the office' },
];
const active = ref(screens[0]);
</script>

<template>
  <main class="home">
    <header>
      <svg v-for="side in ['left', 'right']" :key="side" :class="side" aria-hidden="true" viewBox="0 0 240 160" fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="4">
        <path d="M2 62v36 M12 51v58 M22 36v88 M32 55v50 M42 67v26 M52 45v70 M62 26v108 M72 6v148 M82 24v112 M92 43v74 M102 59v42 M112 68v24 M122 57v46 M132 43v74 M142 53v54 M152 65v30 M162 71v18 M172 65v30 M182 59v42 M192 68v24 M202 72v16 M212 69v22 M222 75v10 M232 78v4" />
      </svg>
      <p class="eyebrow">Self-hosted music player</p>
      <h1>Your music, <em>in one place.</em></h1>
      <p class="intro">Bring your files, YouTube, Spotify, SoundCloud and Bandcamp into one library. Listen in your browser, on Sonos or on Chromecast.</p>
      <div class="terminal" role="group" aria-label="Install with Bash or Zsh">
        <span aria-hidden="true">$</span>
        <code ref="snippet">{{ command }}</code>
        <button type="button" aria-live="polite" @click="copyCommand">
          <svg width="16" height="16" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" fill="none" aria-hidden="true">
            <path v-if="copyLabel === 'Copied'" d="m4 12 5 5L20 6" />
            <g v-else><rect x="8" y="8" width="13" height="13" rx="2" /><path d="M15 5V3H4a1 1 0 0 0-1 1v11h2" /></g>
          </svg>
          {{ copyLabel }}
        </button>
      </div>
      <div class="links">
        <a :href="withBase('/guide/getting-started.html')">Installation guide <span aria-hidden="true">→</span></a>
        <a :href="installer" target="_blank" rel="noopener">View install.sh <span aria-hidden="true">↗</span></a>
      </div>
    </header>

    <section class="preview" aria-label="Explore Melody Manager">
      <div class="screens" role="group" aria-label="Screenshots">
        <button v-for="screen in screens" :key="screen.id" :aria-pressed="active.id === screen.id" @click="active = screen">
          {{ screen.label }}
        </button>
      </div>
      <a :href="withBase(`/screenshots/${active.id}.jpg`)" target="_blank" rel="noopener">
        <img :src="withBase(`/screenshots/${active.id}.jpg`)" :alt="active.alt" width="1376" height="832" />
      </a>
    </section>

    <section class="features" aria-label="Features">
      <article>
        <h2>One server, separate libraries</h2>
        <p>Share the server with your household. Everyone gets their own playlists, likes, listening history and connected accounts.</p>
      </article>
      <article>
        <h2>From headphones to speakers</h2>
        <p>Switch from your browser to a speaker on your network. If it can’t play a file, Melody Manager converts it as you listen.</p>
        <a :href="withBase('/guide/devices.html')">Connect a speaker →</a>
      </article>
      <article>
        <h2>One Docker container</h2>
        <p>Run it on a home server or a Raspberry Pi. Your files stay in their folders, mounted read-only. No separate database needed.</p>
        <a :href="withBase('/guide/docker.html')">Set up Docker →</a>
      </article>
    </section>
  </main>
</template>

<style scoped>
.home {
  --accent: #6d36d9;
  padding: clamp(42px, 6vw, 88px) 20px;
  background: radial-gradient(ellipse 75% 480px at center 610px, #9955ff28, transparent);
}
.dark .home { --accent: #b69aff; }
header { position: relative; text-align: center; }
.left, .right {
  position: absolute;
  top: 24px;
  width: min(19vw, 320px);
  color: var(--accent);
  opacity: .25;
  mask-image: linear-gradient(90deg, black, transparent);
}
.left { left: -20px; }
.right { right: -20px; transform: scaleX(-1); }
.eyebrow {
  color: var(--accent);
  font-size: 12px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: .16em;
}
h1 {
  margin: 14px 0 18px;
  font-size: clamp(48px, 6.4vw, 96px);
  font-weight: 700;
  line-height: 1.05;
  letter-spacing: -.065em;
  text-wrap: balance;
}
em { font-family: Georgia, serif; font-weight: 400; color: var(--accent); letter-spacing: -.045em; margin-inline-start: .07em; }
.intro {
  max-width: 650px;
  margin: auto;
  font-size: clamp(16px, 1.5vw, 19px);
  line-height: 1.6;
  color: var(--vp-c-text-2);
  text-wrap: pretty;
}
.terminal {
  display: flex;
  align-items: center;
  gap: 12px;
  width: fit-content;
  max-width: 100%;
  margin: 30px auto 16px;
  padding: 8px 8px 8px 20px;
  background: #100e1d;
  border: 1px solid #ffffff26;
  border-radius: 14px;
  box-shadow: 0 8px 24px #2512521a;
  color: #f3efff;
  text-align: left;
  font-size: 13px;
}
.terminal span { color: #b69aff; user-select: none; }
code { overflow-wrap: anywhere; user-select: all; line-height: 1.55; }
.terminal button {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  min-width: 100px;
  padding: 9px 14px;
  border-radius: 8px;
  background: #713ada;
  color: white;
  font-weight: 600;
}
.terminal button:hover { background: #8146ed; }
.links { display: flex; justify-content: center; gap: 24px; flex-wrap: wrap; }
.links a, article a { color: var(--accent); font-size: 14px; font-weight: 600; }
.links a + a { color: var(--vp-c-text-2); }
a:hover { text-decoration: underline; }
.preview, .features { max-width: 1080px; margin: 48px auto 0; }
.preview {
  background: #100e1d;
  border: 1px solid #8971c759;
  border-radius: 20px;
  padding: 0 8px 8px;
  box-shadow: 0 18px 48px -16px #301c683d;
}
.screens { display: flex; justify-content: center; gap: 4px; padding: 10px 0; }
.screens button {
  padding: 5px 16px;
  border-radius: 8px;
  font-size: 14px;
  font-weight: 500;
  color: #bbb5cf;
}
.screens button:hover { color: white; }
.screens [aria-pressed="true"] { background: #332654; color: #eee7ff; }
.preview img { width: 100%; height: auto; border-radius: 12px; }
.features { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr)); gap: 32px; }
h2 { font-size: 19px; font-weight: 650; letter-spacing: -.03em; }
article p { margin: 10px 0; color: var(--vp-c-text-2); line-height: 1.65; }
@media (max-width: 980px) {
  .left, .right { display: none; }
  .terminal { display: grid; grid-template-columns: auto 1fr; padding: 14px; }
  .terminal span { align-self: start; }
  .terminal button { grid-column: 1 / -1; }
  .screens { gap: 0; justify-content: space-evenly; }
  .screens button { font-size: 12px; padding: 6px 1.5vw; line-height: 1.2; }
  .preview { margin-top: 32px; padding: 0 4px 4px; border-radius: 14px; }
}
</style>
