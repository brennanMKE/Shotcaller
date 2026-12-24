// Speaks items one after another, a sentence at a time. The next sentence is
// made while the current one plays.
import {phraseLanguage} from "./phrases.mjs";
import {language, sentences} from "./sentences.mjs";

export class Speaker {
  // synth(text, language) gives a clip, and play(clip) gives {done, stop}.
  constructor({synth, play, onChange = () => {}, onError = () => {}}) {
    Object.assign(this, {synth, play, onChange, onError});
    this.queue = [];
    this.current = null; // {item, index, sound}
    this.phrases = new Map(); // clips of fixed phrases
    this.held = false; // someone is talking: play nothing
    this.cut = null; // the item that pause() cut, first in the queue
    this.recent = []; // the last sentences played
  }

  get speaking() { return Boolean(this.current); }

  // Whether there is sound now, and not only a clip on its way.
  get sounding() { return Boolean(this.current?.sound); }

  // item is {text, from, fixed, fresh, onSound}. from is the sentence to begin
  // with, fixed keeps the clips, and fresh() says whether it is still worth
  // saying when its turn comes. Resolves to "done", "stopped" or "dropped".
  say(item) {
    return new Promise((resolve) => {
      this.queue.push({...item, parts: sentences(item.text), resolve});
      if (!this.current) this.#next();
    });
  }

  // Plays nothing until resume(). What is being said stops at once, and waits
  // to go on from the sentence that was cut.
  pause() {
    this.held = true;
    const cut = this.current;
    if (!cut) return;
    this.current = null;
    cut.sound?.stop();
    this.cut = {...cut.item, from: cut.index};
    this.queue.unshift(this.cut);
    this.onChange();
  }

  resume() {
    this.held = false;
    this.cut = null;
    if (!this.current) this.#next();
  }

  // Forgets what pause() cut, because the person said something. Returns it.
  dropCut() {
    const cut = this.cut;
    if (!cut || !this.queue.includes(cut)) return null;
    this.queue = this.queue.filter((item) => item !== cut);
    cut.resolve("stopped");
    this.cut = null;
    return cut;
  }

  // Stops at once and drops what is waiting, or only what match() picks.
  // Returns the item that was cut, with the sentence in from, or null.
  stop(match = () => true) {
    const dropped = this.queue.filter(match);
    this.queue = this.queue.filter((item) => !dropped.includes(item));
    for (const item of dropped) item.resolve("dropped");
    const cut = this.current;
    if (!cut || !match(cut.item)) return null;
    this.current = null;
    cut.sound?.stop();
    cut.item.resolve("stopped");
    this.#next();
    return {...cut.item, from: cut.index};
  }

  async #next() {
    if (this.held) return this.onChange();
    const item = this.queue.shift();
    if (!item) return this.onChange();
    if (item.fresh && !item.fresh()) {
      item.resolve("dropped");
      return this.#next();
    }
    const now = this.current = {item, index: item.from ?? 0, sound: null};
    const mine = () => this.current === now;
    this.onChange();
    let coming = this.#clip(item, now.index);
    let failures = 0;
    for (; now.index < item.parts.length; now.index++) {
      const result = await coming;
      if (!mine()) return;
      coming = this.#clip(item, now.index + 1);
      if (result.error) {
        this.onError(result.error);
        if (++failures === 2) break; // the server is gone
        continue;
      }
      failures = 0;
      try {
        const sound = await this.play(result.clip);
        if (!mine()) return sound.stop();
        now.sound = sound;
        this.recent = [...this.recent, item.parts[now.index]].slice(-6);
        item.onSound?.();
        item.onSound = null;
        await sound.done;
      } catch (error) {
        this.onError(error);
      }
      if (!mine()) return;
      now.sound = null;
    }
    this.current = null;
    item.resolve("done");
    this.#next();
  }

  // Never rejects, because nobody may be waiting for it any more.
  async #clip(item, index) {
    const text = item.parts[index];
    if (text === undefined) return {};
    if (this.phrases.has(text)) return {clip: this.phrases.get(text)};
    try {
      const clip = await this.synth(text, phraseLanguage(item.text) ?? language(text));
      if (item.fixed) this.phrases.set(text, clip);
      return {clip};
    } catch (error) {
      return {error};
    }
  }
}
