// What is going on: requests with agents, and what is being spoken. It has no
// browser dependencies. The page draws it after every onChange.
import {language} from "./sentences.mjs";
import {activity, phrase} from "./phrases.mjs";

const firstProgress = 45_000, nextProgress = 60_000; // milliseconds

export class Conversation {
  // ask(run) gives a promise of {spoken, full}; interrupt(id) stops a run.
  constructor({speaker, ask, interrupt, chime = () => {}, onChange = () => {}, options = {progress: true},
    setTimer = (fn, ms) => setTimeout(fn, ms), clearTimer = (id) => clearTimeout(id), now = () => performance.now(), newID = () => crypto.randomUUID()}) {
    Object.assign(this, {speaker, ask, interrupt, chime, onChange, options, setTimer, clearTimer, now, newID});
    this.microphone = "off"; // off, waiting, on
    this.hearing = false;
    this.finishing = false; // the words are being transcribed
    this.runs = []; // oldest first
    this.replay = null; // {text, from} to say again
  }

  get active() { return this.runs.filter((r) => r.state === "working" || r.state === "stopping"); }

  get phase() {
    if (this.hearing) return "hearing";
    if (this.finishing) return "finishing turn";
    if (this.speaker.speaking) return "speaking";
    if (this.active.length) return "working";
    return this.microphone === "on" ? "listening" : "idle";
  }

  set(changes) {
    Object.assign(this, changes);
    this.onChange();
  }

  // Sends a request and speaks the answer. Resolves when the run has ended.
  async request(text, to, heard = 0) {
    const run = {id: this.newID(), text, to, state: "working", step: "", language: language(text), times: {}};
    const start = this.now();
    if (heard) run.times.text = heard;
    this.runs.push(run);
    this.replay = null;
    this.chime();
    this.#plan(run, firstProgress);
    this.onChange();
    try {
      const answer = await this.ask(run);
      if (run.state !== "working") return this.#end(run, "stopped"); // too late to matter
      this.#end(run, "done");
      run.times.answer = this.now() - start;
      run.answer = answer.full;
      run.spoken = answer.spoken;
      const ready = this.now();
      this.#answer(run, {text: answer.spoken, onSound: () => { run.times.sound = this.now() - ready; this.onChange(); }});
    } catch (error) {
      if (run.state !== "working") {
        this.#end(run, "stopped");
      } else {
        this.#end(run, error?.cause?.code === "interrupted" ? "stopped" : "failed");
        run.error = error?.message || String(error);
        const why = run.state === "stopped" ? "stopped" : error?.cause?.code === "offline" ? "offline" : "failed";
        this.speaker.say({text: phrase(run.language, why), kind: "notice", fixed: true});
      }
    }
    this.onChange();
  }

  step(id, text) {
    const run = this.runs.find((r) => r.id === id);
    if (run?.state !== "working") return;
    run.step = text;
    this.onChange();
  }

  // Silence, and nothing else: agents go on, and the answer stays.
  stopSpeaking() {
    const cut = this.speaker.stop();
    // Progress lines are not worth hearing again.
    if (cut && this.runs.some((r) => r.spoken === cut.text)) this.replay = {text: cut.text};
    this.onChange();
  }

  sayAgain(run = null) {
    const text = run?.spoken ?? this.replay?.text;
    if (!text) return;
    this.replay = null;
    this.speaker.stop();
    this.#answer(null, {text});
    this.onChange();
  }

  // Stops the agents but not the conversation, and not what is being spoken.
  stopAgents(id = null) {
    for (const run of this.active) {
      if (run.state !== "working" || (id && run.id !== id)) continue;
      run.state = "stopping";
      this.clearTimer(run.timer);
      this.speaker.stop((item) => item.run === run);
      this.interrupt(run.id);
    }
    this.onChange();
  }

  #answer(run, item) {
    if (item.text) this.speaker.say({...item, kind: "answer", run});
  }

  #end(run, state) {
    run.state = state;
    run.step = "";
    this.clearTimer(run.timer);
    this.onChange();
  }

  #plan(run, wait) {
    run.timer = this.setTimer(() => {
      if (run.state !== "working") return;
      if (this.options.progress && !this.speaker.speaking && !this.hearing) {
        this.speaker.say({text: phrase(run.language, activity(run.step)), kind: "progress", fixed: true, run,
          fresh: () => run.state === "working"});
      }
      this.#plan(run, nextProgress);
    }, wait);
  }
}
