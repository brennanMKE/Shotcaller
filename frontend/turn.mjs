// Decides when someone has finished speaking, from loudness alone. This is a
// stand-in until Earshot's segmenter and turn controller (its issues 0001 to
// 0004) are built. Time is counted in samples, never by the clock.
import {rms} from "./audio.mjs";

export class TurnDetector {
  constructor(sampleRate, {silence = 1.2, minSpeech = 0.25, before = 0.3, longest = 60} = {}) {
    Object.assign(this, {sampleRate, silence, minSpeech, before, longest});
    this.floor = 0.003;
    this.reset();
  }

  reset() {
    this.blocks = [];
    this.speech = 0;
    this.quiet = 0;
    this.length = 0;
  }

  get hearing() { return this.speech >= this.minSpeech; }

  // Takes one block. Returns the turn's blocks when it has ended, or null.
  push(block) {
    const seconds = block.length / this.sampleRate;
    const level = rms([block]);
    const loud = level > Math.max(0.008, this.floor * 3);
    // Follow the room's noise: down quickly, up slowly.
    if (!loud) this.floor += (level - this.floor) * (level < this.floor ? 0.2 : 0.02);
    else this.floor *= 1 + 0.02 * seconds;
    this.blocks.push(block);
    this.length += seconds;
    if (loud) {
      this.speech += seconds;
      this.quiet = 0;
    } else {
      this.quiet += seconds;
    }
    if (!this.hearing) {
      if (this.quiet > this.before) this.speech = 0; // a click, not speech
      // Keep a little sound from before the speech, so first words are whole.
      while (!this.speech && this.length > this.before) {
        this.length -= this.blocks.shift().length / this.sampleRate;
      }
      return null;
    }
    if (this.quiet < this.silence && this.length < this.longest) return null;
    const turn = this.blocks;
    this.reset();
    return turn;
  }
}
