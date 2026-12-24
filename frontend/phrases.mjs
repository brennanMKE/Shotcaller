// What the app itself says, in the language of the request.

const phrases = {
  en: {
    failed: "That didn't work. The details are on the screen.",
    offline: "That computer isn't connected.",
    away: "I lost that computer, and the answer will come when it is back.",
    permission: "I need your permission on the screen.",
    ready: "An earlier answer is ready on the screen.",
    stopped: "Stopped.",
    nothing: "Nothing is running.",
    noAnswer: "There is nothing to repeat.",
    which: "More than one agent has a name like that. Please choose one on the screen.",
    from: "From {name}.",
    selected: "You are now talking to {name}.",
    working: "Still working on it.",
    reading: "Still working. I'm reading files.",
    editing: "Still working. I'm changing files.",
    running: "Still working. I'm running commands.",
    searching: "Still working. I'm searching.",
  },
  ko: {
    failed: "잘 되지 않았어요. 자세한 내용은 화면에 있어요.",
    offline: "그 컴퓨터는 연결되어 있지 않아요.",
    away: "그 컴퓨터와 연결이 끊어져서, 다시 연결되면 답을 보여 드릴게요.",
    permission: "화면에서 허락해 주세요.",
    ready: "이전 요청의 답이 화면에 있어요.",
    stopped: "중지했어요.",
    nothing: "실행 중인 작업이 없어요.",
    noAnswer: "다시 말할 내용이 없어요.",
    which: "비슷한 이름의 에이전트가 여러 개 있어요. 화면에서 골라 주세요.",
    from: "{name}의 답이에요.",
    selected: "이제 {name}에게 말할 수 있어요.",
    working: "아직 작업하고 있어요.",
    reading: "아직 작업 중이에요. 파일을 읽고 있어요.",
    editing: "아직 작업 중이에요. 파일을 고치고 있어요.",
    running: "아직 작업 중이에요. 명령을 실행하고 있어요.",
    searching: "아직 작업 중이에요. 찾아보고 있어요.",
  },
};

export const phrase = (language, key, name = "") => (phrases[language] ?? phrases.en)[key].replace("{name}", () => name);

// Steps hold paths and commands, which sound bad, so only their kind is spoken.
export function activity(step) {
  const verb = step.split(" ")[0].toLowerCase();
  if (/^(read|list|open)/.test(verb)) return "reading";
  if (/^(edit|writ|creat|updat|chang)/.test(verb)) return "editing";
  if (/^(run|execut)/.test(verb)) return "running";
  if (/^(search|find|look|fetch|brows)/.test(verb)) return "searching";
  return "working";
}
