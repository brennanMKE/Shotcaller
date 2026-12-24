// What the app itself says, in the language of the request.

const phrases = {
  en: {
    failed: "That didn't work. The details are on the screen.",
    offline: "I lost the connection to that computer.",
    stopped: "Stopped.",
    working: "Still working on it.",
    reading: "Still working. I'm reading files.",
    editing: "Still working. I'm changing files.",
    running: "Still working. I'm running commands.",
    searching: "Still working. I'm searching.",
  },
  ko: {
    failed: "잘 되지 않았어요. 자세한 내용은 화면에 있어요.",
    offline: "그 컴퓨터와 연결이 끊어졌어요.",
    stopped: "중지했어요.",
    working: "아직 작업하고 있어요.",
    reading: "아직 작업 중이에요. 파일을 읽고 있어요.",
    editing: "아직 작업 중이에요. 파일을 고치고 있어요.",
    running: "아직 작업 중이에요. 명령을 실행하고 있어요.",
    searching: "아직 작업 중이에요. 찾아보고 있어요.",
  },
};

export const phrase = (language, name) => phrases[language][name];

// Steps hold paths and commands, which sound bad, so only their kind is spoken.
export function activity(step) {
  const verb = step.split(" ")[0].toLowerCase();
  if (/^(read|list|open)/.test(verb)) return "reading";
  if (/^(edit|writ|creat|updat|chang)/.test(verb)) return "editing";
  if (/^(run|execut)/.test(verb)) return "running";
  if (/^(search|find|look|fetch|brows)/.test(verb)) return "searching";
  return "working";
}
