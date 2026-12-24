// Speaks items one after another, a sentence at a time. The next sentence is
// made while the current one plays.
import {language, sentences} from "./sentences.mjs";

export class Speaker {
  // synth(text, language) gives a clip, and play(clip) gives {done, stop}.
  constructor({synth, play, onChange = () => {}, onError = () => {}}) {
    Object.assign(this, {synth, play, onChange, onError});
    this.queue = [];
    this.current = null; // {item, index, sound}
    this.phrases = new Map(); // clips of fixed phrases
  }

  get speaking() { return Boolean(this.current); }

  // item is {text, from, fixed, fresh, onSound}. from is the sentence to begin
  // with, fixed keeps the clips, and fresh() says whether it is still worth
  // saying when its turn comes. Resolves to "done", "stopped" or "dropped".
  say(item) {
    return new Promise((resolve) => {
      this.queue.push({...item, parts: sentences(item.text), resolve});
      if (!this.current) this.#next();
    });
  }

  // Stops at once and drops what is waiting, or only what match() picks.
  // Returns {text, from} to go on with the sentence that was cut, or null.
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
    return {text: cut.item.text, from: cut.index};
  }

  async #next() {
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
    for (; now.index < item.parts.length; now.index++) {
      const result = await coming;
      if (!mine()) return;
      coming = this.#clip(item, now.index + 1);
      if (result.error) {
        this.onError(result.error);
        continue;
      }
      try {
        const sound = await this.play(result.clip);
        if (!mine()) return sound.stop();
        now.sound = sound;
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
      const clip = await this.synth(text, language(text));
      if (item.fixed) this.phrases.set(text, clip);
      return {clip};
    } catch (error) {
      return {error};
    }
  }
}
