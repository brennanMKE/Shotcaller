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
  if (current.state !== "running") await current.resume();
  return current;
}

// Starts capture and calls onBlock with mono samples until stop() is called.
export async function openMicrophone(onBlock, {echoCancellation = true, device = ""} = {}) {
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
    node.port.onmessage = (event) => onBlock(event.data);
    source.connect(node);
    const track = stream.getAudioTracks()[0];
    return {
      sampleRate: ctx.sampleRate,
      settings: track.getSettings(),
      stop() {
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
  const done = new Promise((resolve) => { source.onended = resolve; });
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
