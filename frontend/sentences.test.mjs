import test from "node:test";
import assert from "node:assert/strict";
import {language, sentences} from "./sentences.mjs";

const check = (name, text, want, longest) => test(name, () => assert.deepEqual(sentences(text, longest), want));

check("English", "All of the tests passed today. I changed two of the files! Do you want to see them?",
  ["All of the tests passed today.", "I changed two of the files!", "Do you want to see them?"]);
check("Korean", "테스트가 모두 통과했고 문제가 하나도 없었습니다. 파일 두 개를 고쳤는데 확인해 보시겠어요? 필요하면 다시 말씀해 주세요.",
  ["테스트가 모두 통과했고 문제가 하나도 없었습니다.", "파일 두 개를 고쳤는데 확인해 보시겠어요?", "필요하면 다시 말씀해 주세요."]);
check("numbers and versions", "Version 2.10.1 is about 3.5 times faster than before. It is out now.",
  ["Version 2.10.1 is about 3.5 times faster than before.", "It is out now."]);
check("abbreviations", "Dr. J. Smith sent a few notes, e.g. The plan and No. 5 on the list. They all arrived here at 5 p.m. The rest comes later.",
  ["Dr. J. Smith sent a few notes, e.g. The plan and No. 5 on the list.", "They all arrived here at 5 p.m.", "The rest comes later."]);
check("short ones join", "Yes. Done. It works now.", ["Yes. Done. It works now."]);
check("languages stay apart", "Done. 모두 끝났습니다.", ["Done.", "모두 끝났습니다."]);
check("quotes", "It said \"The build has failed.\" Then it stopped working altogether.",
  ["It said \"The build has failed.\"", "Then it stopped working altogether."]);
check("lines and lists", "1. Read the whole file first\n2. Change the first line", ["1. Read the whole file first", "2. Change the first line"]);
check("nothing", " \n ", []);

test("long text is cut at a comma or space, and nothing is lost", () => {
  const long = "one two three, ".repeat(20).trim();
  const parts = sentences(long, 60);
  assert.ok(parts.length > 4 && parts.every((p) => p.length <= 60 && p.length > 20), JSON.stringify(parts));
  assert.equal(parts.join(" "), long);
  assert.deepEqual(sentences("가".repeat(25), 10).map((p) => p.length), [10, 10, 5]);
});
test("language", () => {
  assert.equal(language("README를 고쳤어요"), "ko");
  assert.equal(language("Fixed the README"), "en");
});
