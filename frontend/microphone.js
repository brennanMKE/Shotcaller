// Owns one AudioContext for capture and playback, so stopping sound is immediate.
let context = null;
let ready = null;

export async function audioContext() {
  if (!context) {
    context = new AudioContext();
    ready = context.audioWorklet.addModule("/capture-worklet.js");
    // Let a later call try again if the worklet could not be loaded.
    ready.catch(() => { context = null; });
  }
  const current = context;
  await ready;
  if (current.state !== "running") {
    let timer;
    const late = new Promise((resolve, reject) => { timer = setTimeout(() => reject(new Error("The sound output does not start")), 5000); });
    try {
      await Promise.race([current.resume(), late]);
    } catch (error) {
      if (context === current) giveUp();
      throw error;
    } finally {
      clearTimeout(timer);
    }
  }
  return current;
}

// The next sound gets a new context. A microphone on the old one gets no
// samples any more, so its user notices and opens it again.
function giveUp() {
  context.close().catch(() => {});
  context = null;
}

// Starts capture and calls onBlock with mono samples until stop() is called.
// onLost() is called if the microphone ends by itself.
export async function openMicrophone(onBlock, {echoCancellation = true, device = "", onLost = () => {}} = {}) {
  if (!navigator.mediaDevices?.getUserMedia) throw new Error("This web view has no microphone support");
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {echoCancellation, noiseSuppression: true, autoGainControl: true, channelCount: 1,
      ...(device && {deviceId: device})}, // another one if it is not connected
  });
  const release = () => stream.getTracks().forEach((t) => t.stop());
  try {
    const ctx = await audioContext();
    const source = ctx.createMediaStreamSource(stream);
    const node = new AudioWorkletNode(ctx, "capture", {numberOfOutputs: 0, channelCount: 1, channelCountMode: "explicit"});
    // Not every web view says that a microphone is gone. Samples come all the
    // time, also in silence, so their absence says it too. Counting the checks
    // leaves out the time that the computer slept.
    let checks = 0;
    node.port.onmessage = (event) => { checks = 0; onBlock(event.data); };
    const watch = setInterval(() => { if (++checks > 3) lost(); }, 1000);
    const lost = () => { clearInterval(watch); onLost(); };
    source.connect(node);
    const track = stream.getAudioTracks()[0];
    track.onended = lost;
    return {
      sampleRate: ctx.sampleRate,
      settings: track.getSettings(),
      stop() {
        clearInterval(watch);
        track.onended = null;
        node.port.onmessage = null;
        source.disconnect();
        release();
      },
    };
  } catch (error) {
    release();
    throw error;
  }
}

// Plays an encoded clip. Returns {done, stop}.
export async function play(bytes) {
  const ctx = await audioContext();
  const source = ctx.createBufferSource();
  source.buffer = await ctx.decodeAudioData(bytes.buffer.slice(0));
  source.connect(ctx.destination);
  let watch;
  const done = new Promise((resolve) => {
    source.onended = resolve;
    // The system can suspend the sound, for example when the computer sleeps or
    // the headset is gone. Then the clip never ends.
    let at = -1, still = 0;
    watch = setInterval(() => {
      still = ctx.currentTime === at ? still + 1 : 0;
      at = ctx.currentTime;
      if (still === 1) ctx.resume().catch(() => {});
      if (still < 5) return;
      if (context === ctx) giveUp();
      resolve();
    }, 1000);
  }).finally(() => clearInterval(watch));
  source.start();
  return {done, stop: () => source.stop(), seconds: source.buffer.duration};
}

// Two soft notes: the request was heard.
export async function chime() {
  const ctx = await audioContext();
  for (const [i, pitch] of [660, 880].entries()) {
    const at = ctx.currentTime + i * 0.09;
    const tone = ctx.createOscillator();
    const gain = ctx.createGain();
    tone.frequency.value = pitch;
    gain.gain.setValueAtTime(0, at);
    gain.gain.linearRampToValueAtTime(0.08, at + 0.01);
    gain.gain.exponentialRampToValueAtTime(0.001, at + 0.16);
    tone.connect(gain).connect(ctx.destination);
    tone.start(at);
    tone.stop(at + 0.17);
  }
}

// Lists microphones. Their names are empty until the microphone is allowed.
export async function microphones() {
  const all = await navigator.mediaDevices?.enumerateDevices() ?? [];
  return all.filter((d) => d.kind === "audioinput" && d.deviceId && d.deviceId !== "default").map((d) => ({id: d.deviceId, name: d.label}));
}
