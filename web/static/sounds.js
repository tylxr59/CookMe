// Sounds for the lucky spinner. People can drop start, tick, and done audio
// files into data/sounds; otherwise CookMe plays small synthesized ones.

const TICK_VOICES = 8;

export function createSounds(custom = {}) {
  return custom.start || custom.tick || custom.done ? fileSounds(custom) : synthSounds();
}

function fileSounds(custom) {
  const make = (name) => {
    if (!custom[name]) return null;
    const audio = new Audio(`sounds/${encodeURIComponent(custom[name])}`);
    audio.preload = "auto";
    return audio;
  };
  const start = make("start");
  const done = make("done");
  const ticks = custom.tick ? Array.from({ length: TICK_VOICES }, () => make("tick")) : [];
  const fallback = synthSounds();
  let tickIndex = 0;

  function play(audio) {
    audio.pause();
    audio.currentTime = 0;
    audio.play().catch(() => {});
  }

  return {
    play(name) {
      if (name === "tick" && ticks.length) {
        play(ticks[tickIndex]);
        tickIndex = (tickIndex + 1) % ticks.length;
      } else if (name === "start" && start) {
        play(start);
      } else if (name === "done" && done) {
        play(done);
      } else {
        fallback.play(name);
      }
    },
    stop() {
      [start, done, ...ticks].forEach((audio) => {
        if (!audio) return;
        audio.pause();
        audio.currentTime = 0;
      });
      fallback.stop();
    },
    // How long the start sound plays before the reel moves, in ms.
    startDelay() {
      return start && Number.isFinite(start.duration) ? start.duration * 1000 : fallback.startDelay();
    }
  };
}

function synthSounds() {
  let context;
  let output;

  function audio() {
    const AudioContext = window.AudioContext || window.webkitAudioContext;
    if (!AudioContext) return null;
    if (!context) {
      context = new AudioContext();
      output = context.createGain();
      output.gain.value = 0.5;
      output.connect(context.destination);
    }
    if (context.state === "suspended") context.resume().catch(() => {});
    return context;
  }

  // One enveloped tone.
  function tone(ctx, { frequency, type = "sine", start = 0, attack = 0.005, decay = 0.2, volume = 0.3, slideTo }) {
    const at = ctx.currentTime + start;
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = type;
    osc.frequency.setValueAtTime(frequency, at);
    if (slideTo) osc.frequency.exponentialRampToValueAtTime(slideTo, at + attack + decay);
    gain.gain.setValueAtTime(0.0001, at);
    gain.gain.exponentialRampToValueAtTime(volume, at + attack);
    gain.gain.exponentialRampToValueAtTime(0.0001, at + attack + decay);
    osc.connect(gain).connect(output);
    osc.start(at);
    osc.stop(at + attack + decay + 0.05);
  }

  const sounds = {
    // A rising shimmer while the case "opens".
    start(ctx) {
      [523.25, 659.25, 783.99, 1046.5].forEach((frequency, index) => {
        tone(ctx, { frequency, type: "triangle", start: index * 0.09, decay: 0.32, volume: 0.16 });
      });
      tone(ctx, { frequency: 180, type: "sawtooth", decay: 0.5, volume: 0.04, slideTo: 720 });
    },
    // A short wooden click as each card passes the marker.
    tick(ctx) {
      tone(ctx, { frequency: 1900, type: "square", attack: 0.001, decay: 0.03, volume: 0.07, slideTo: 900 });
    },
    // A bright two-note chime for the winner.
    done(ctx) {
      tone(ctx, { frequency: 783.99, type: "triangle", decay: 0.6, volume: 0.22 });
      tone(ctx, { frequency: 1174.66, type: "triangle", start: 0.12, decay: 1.1, volume: 0.22 });
      tone(ctx, { frequency: 1567.98, type: "sine", start: 0.12, decay: 1.4, volume: 0.08 });
    }
  };

  return {
    play(name) {
      const ctx = audio();
      if (ctx && sounds[name]) sounds[name](ctx);
    },
    stop() {},
    startDelay() {
      return 650;
    }
  };
}
