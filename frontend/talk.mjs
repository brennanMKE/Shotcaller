// Turns the microphone into turns: all the time, or while a button is held.
import {TurnDetector} from "./turn.mjs";

const tail = 0.3; // seconds of sound to ignore after the app has spoken
const shortest = 0.3; // seconds; less is an accidental press

export class Listener {
  // open(onBlock) opens the microphone. onTurn(blocks, sampleRate) takes a
  // turn, and onHearing(on) says whether someone is speaking. deaf() says
  // whether the app is speaking and must not hear itself. silence() is how
  // many quiet seconds end a turn.
  constructor({open, onTurn, onHearing, deaf, silence = () => 1.2}) {
    Object.assign(this, {open, onTurn, onHearing, deaf, silence});
    this.microphone = null;
    this.wanted = null; // the start() that counts
  }

  // Listens until stop(). Resolves to whether it is listening.
  start() {
    let wait = 0;
    return this.#open((block, sampleRate) => {
      const detector = this.detector ??= new TurnDetector(sampleRate, {silence: this.silence()});
      if (this.deaf()) wait = tail;
      if (wait > 0) {
        wait -= block.length / sampleRate;
        detector.reset();
        return this.onHearing(false);
      }
      const turn = detector.push(block);
      if (turn) this.onTurn(turn, sampleRate);
      else this.onHearing(detector.hearing);
    });
  }

  // Ends the turn now, without waiting for quiet.
  finish() {
    if (!this.detector?.hearing) return;
    const {blocks, sampleRate} = this.detector;
    this.detector.reset();
    this.onTurn(blocks, sampleRate);
  }

  // Forgets what was said, and goes on listening.
  discard() {
    this.detector?.reset();
    if (this.blocks) { // while a button is held
      this.blocks = null;
      this.#close();
    }
    this.onHearing(false);
  }

  // Records until release().
  press() {
    this.blocks = [];
    return this.#open((block, sampleRate) => {
      this.blocks?.push(block);
      this.sampleRate = sampleRate;
    }).then((open) => {
      if (open) this.onHearing(true);
      return open;
    });
  }

  // Ends a press. Returns whether there was enough to send.
  release() {
    const blocks = this.blocks ?? [];
    this.blocks = null;
    this.#close();
    if (blocks.reduce((n, b) => n + b.length, 0) < shortest * this.sampleRate || !blocks.length) {
      this.onHearing(false);
      return false;
    }
    this.onTurn(blocks, this.sampleRate);
    return true;
  }

  stop() {
    this.#close();
    this.onHearing(false);
  }

  #close() {
    this.wanted = null;
    this.microphone?.stop();
    this.microphone = null;
    this.detector = null;
  }

  async #open(onBlock) {
    this.#close();
    const wanted = this.wanted = {};
    let opened = null;
    opened = await this.open((block) => {
      if (opened && this.wanted === wanted) onBlock(block, opened.sampleRate);
    });
    if (this.wanted !== wanted) { // stopped while it was opening
      opened.stop();
      return false;
    }
    this.microphone = opened;
    return true;
  }
}
