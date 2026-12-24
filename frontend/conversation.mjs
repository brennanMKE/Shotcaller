// What is going on: requests with agents, and what is being spoken. It has no
// browser dependencies. The page draws it after every onChange.
import {command} from "./commands.mjs";
import {isEcho} from "./echo.mjs";
import {activity, phrase} from "./phrases.mjs";
import {route} from "./routing.mjs";
import {language} from "./sentences.mjs";

const firstProgress = 45_000, nextProgress = 60_000; // milliseconds

export const sameAgent = (a, b) => a?.runner === b?.runner && a?.agent === b?.agent;

export class Conversation {
  // ask(run) gives a promise of {spoken, full}; interrupt(id) stops a run.
  // onEnd(run, milliseconds) follows every run that was not stopped.
  // agents() lists {runner, agent, online}, and selected() is one of them.
  constructor({speaker, ask, interrupt, agents = () => [], selected = () => null, select = () => {}, chime = () => {}, onChange = () => {}, onEnd = () => {},
    options = {progress: true}, setTimer = (fn, ms) => setTimeout(fn, ms), clearTimer = (id) => clearTimeout(id),
    now = () => performance.now(), newID = () => crypto.randomUUID()}) {
    Object.assign(this, {speaker, ask, interrupt, agents, selected, select, chime, onChange, onEnd, options, setTimer, clearTimer, now, newID});
    this.microphone = "off"; // off, waiting, on
    this.hearing = false;
    this.finishing = 0; // turns that are being transcribed
    this.turns = Promise.resolve(); // so that turns are handled in order
    this.runs = []; // oldest first
    this.last = null; // the last answer spoken, to say again
    this.silenced = false; // whether the last answer was cut
    this.choice = null; // {agents, text}: which agent is a request for?
    this.problem = "";
    this.unheard = null; // a turn that could not be transcribed: transcribe() again
  }

  get active() { return this.runs.filter((r) => r.state === "working" || r.state === "stopping"); }

  get phase() {
    if (this.hearing) return "hearing";
    if (this.finishing) return "finishing turn";
    if (this.speaker.speaking) return "speaking";
    if (this.active.length) return "working";
    return this.microphone === "on" ? "listening" : "idle";
  }

  // Whether a run waits for another one with the same agent.
  waiting(run) {
    return run.state === "working" && run.delivery === "queued" &&
      this.active.some((r) => r !== run && sameAgent(r.to, run.to) && this.runs.indexOf(r) < this.runs.indexOf(run));
  }

  set(changes) {
    Object.assign(this, changes);
    this.onChange();
  }

  // Someone began to speak, or it was only a noise.
  hear(on) {
    if (on === this.hearing) return;
    this.hearing = on;
    if (on) this.speaker.pause();
    else this.#rest();
    this.onChange();
  }

  // Playback goes on once nobody is talking and every turn is understood.
  #rest() {
    if (!this.hearing && !this.finishing) this.speaker.resume();
  }

  // Takes what someone said. transcribe() gives a promise of the text.
  turn(transcribe) {
    const start = this.now();
    this.hearing = false;
    this.finishing++;
    this.problem = "";
    this.unheard = null;
    this.speaker.pause();
    this.onChange();
    const text = transcribe();
    text.catch(() => {}); // handled below, in its turn
    return this.turns = this.turns.then(async () => {
      try {
        const heard = (await text).trim();
        // Only a turn that cut the app's voice can hold its words.
        if (heard && !(this.speaker.cut && isEcho(heard, this.speaker.recent.join(" ")))) {
          const cut = this.speaker.dropCut();
          if (cut?.kind === "answer") this.silenced = true;
          this.say(heard, {spoken: true, heard: this.now() - start});
        }
      } catch (error) {
        if (error?.cause?.code !== "no_speech") {
          this.problem = error?.message || String(error);
          this.unheard = transcribe;
        }
      }
      this.finishing--;
      this.#rest();
      this.onChange();
    });
  }

  // Transcribes the last failed turn again, or forgets it.
  retry() {
    if (this.unheard) return this.turn(this.unheard);
  }

  forget() {
    this.set({unheard: null, problem: ""});
  }

  // Does what a person said or typed: a command, or a request to an agent.
  say(text, {spoken = false, heard = 0} = {}) {
    this.problem = "";
    this.choice = null;
    const tell = (key, name) => this.speaker.say({text: phrase(language(text), key, name), kind: "notice"});
    switch (command(text)) {
      case "stop agent": {
        const running = this.active.length > 0;
        this.stopSpeaking();
        this.stopAgents();
        if (spoken) tell(running ? "stopped" : "nothing");
        return;
      }
      case "stop speaking":
        return this.stopSpeaking();
      case "say again":
        if (!this.last) return tell("noAnswer");
        return this.sayAgain();
    }
    const known = this.agents().map((a) => ({...a, name: a.agent}));
    const {to, ask, text: request} = route(text, known);
    if (ask) {
      this.choice = {agents: ask, text: request};
      tell("which");
      return this.onChange();
    }
    if (to && !request) {
      this.select(to);
      tell("selected", to.agent);
      return this.onChange();
    }
    const target = to ?? this.selected();
    if (!target) return this.set({problem: "There is no agent to ask."});
    this.request(request, {runner: target.runner, agent: target.agent}, heard);
  }

  // Answers the question which agent was meant.
  choose(agent) {
    const {text} = this.choice;
    this.choice = null;
    this.speaker.stop((item) => item.kind === "notice");
    if (text) this.request(text, {runner: agent.runner, agent: agent.agent});
    else this.select(agent);
    this.onChange();
  }

  // Sends a request and speaks the answer. Resolves when the run has ended.
  async request(text, to, heard = 0) {
    const run = {id: this.newID(), text, to, state: "working", delivery: "", step: "", language: language(text), times: {}};
    const start = this.now();
    if (heard) run.times.text = heard;
    this.runs.push(run);
    this.silenced = false;
    this.chime();
    this.#plan(run, firstProgress);
    this.onChange();
    try {
      const answer = await this.ask(run);
      if (run.state !== "working") return this.#end(run, "stopped"); // too late to matter
      this.#end(run, "done");
      this.onEnd(run, this.now() - start);
      run.times.answer = this.now() - start;
      if (run.delivery === "steered" && !answer.full) return; // the run it joined has the answer
      run.answer = answer.full;
      run.spoken = answer.spoken;
      if (!sameAgent(to, this.selected()) && this.agents().length > 1) {
        run.spoken = `${phrase(language(answer.spoken), "from", to.agent)} ${answer.spoken}`;
      }
      if (answer.late) { // too old to read out without being asked
        this.last = run;
        this.speaker.say({text: phrase(run.language, "ready"), kind: "notice", fixed: true});
        return this.onChange();
      }
      const ready = this.now();
      this.#answer(run, () => { run.times.sound = this.now() - ready; this.onChange(); });
    } catch (error) {
      if (run.state !== "working") {
        this.#end(run, "stopped");
      } else {
        const code = error?.cause?.code;
        this.#end(run, code === "interrupted" ? "stopped" : code === "away" ? "away" : "failed");
        run.error = error?.message || String(error);
        if (run.state === "failed") this.onEnd(run, this.now() - start);
        const why = run.state === "stopped" ? "stopped" : ["offline", "away"].includes(code) ? code : "failed";
        this.speaker.say({text: phrase(run.language, why), kind: "notice", fixed: true});
      }
    }
    this.onChange();
  }

  // Shows a stored conversation, or none, in place of the agent's ended runs.
  show(to, turns = []) {
    const past = turns.map((t) => ({id: t.id, text: t.request, to, step: "", delivery: "", times: {}, language: language(t.request),
      state: {completed: "done", failed: "failed"}[t.status] ?? "stopped", error: t.error, answer: t.status === "completed" ? t.full : undefined, spoken: t.spoken}));
    const active = this.active;
    this.runs = [...this.runs.filter((r) => !sameAgent(r.to, to)), ...past.filter((p) => !active.some((a) => a.id === p.id)), ...active.filter((r) => sameAgent(r.to, to))];
    this.onChange();
  }

  accept(id, delivery) {
    const run = this.runs.find((r) => r.id === id);
    if (!run) return;
    run.delivery = delivery;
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
    if (cut?.kind === "answer") this.silenced = true;
    this.onChange();
  }

  sayAgain() {
    if (!this.last) return;
    this.speaker.stop();
    this.#answer(this.last);
    this.onChange();
  }

  // Stops one run or all of them, but not the conversation, and not what is
  // being spoken.
  stopAgents(id = null) {
    // The newest first, so that one that waits doesn't start in between.
    for (const run of this.active.reverse()) {
      if (run.state !== "working" || (id && run.id !== id)) continue;
      run.state = "stopping";
      this.clearTimer(run.timer);
      this.speaker.stop((item) => item.run === run);
      this.interrupt(run.id);
    }
    this.onChange();
  }

  #answer(run, onSound) {
    if (!run.spoken) return;
    this.last = run;
    this.silenced = false;
    this.speaker.say({text: run.spoken, kind: "answer", run, onSound});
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
      // One line at a time is enough, also when several agents work.
      if (this.options.progress && !this.speaker.speaking && !this.hearing && !this.finishing && !this.waiting(run)) {
        this.speaker.say({text: phrase(run.language, activity(run.step)), kind: "progress", fixed: true, run,
          fresh: () => run.state === "working"});
      }
      this.#plan(run, nextProgress);
    }, wait);
  }
}
