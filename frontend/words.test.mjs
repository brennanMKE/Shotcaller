import test from "node:test";
import assert from "node:assert/strict";
import {command} from "./commands.mjs";
import {isEcho} from "./echo.mjs";
import {route} from "./routing.mjs";

const agents = ["Elliot", "Mina", "Mina Kim", "보람", "Sam", "Iris"].map((name) => ({name}));
const routed = (text, list = agents) => {
  const r = route(text, list);
  return [r.ask ? r.ask.map((a) => a.name) : r.to?.name ?? null, r.text];
};

test("names at the start choose the agent", () => {
  for (const [said, name, rest] of [
    ["Elliot, run the tests.", "Elliot", "run the tests."],
    ["Hey Elliot run the tests", "Elliot", "run the tests"],
    ["Eliot, run the tests.", "Elliot", "run the tests."],
    ["Elly it, run the tests.", "Elliot", "run the tests."],
    ["Mina Kim, are you there?", "Mina Kim", "are you there?"],
    ["Mina, are you there?", "Mina", "are you there?"],
    ["보람아, 테스트 돌려 줘", "보람", "테스트 돌려 줘"],
    ["보람 테스트 돌려 줘", "보람", "테스트 돌려 줘"],
    ["보랑님, 테스트 돌려 줘", "보람", "테스트 돌려 줘"], // one letter misheard
    ["Elliot.", "Elliot", ""],
  ]) assert.deepEqual(routed(said), [name, rest], said);
});

test("other requests are left alone", () => {
  for (const said of [
    "Run the tests and tell Elliot", "Ask Mina about it", "Same as before, please", "Idiot, that is wrong",
    "Eliot run the tests", // not exact, and nothing shows that it is a name
    "Same, please.", "테스트 돌려 줘", "보통, 어떻게 해?", "사람아, 도와줘", "보랑 테스트 돌려 줘", "",
  ]) assert.deepEqual(routed(said), [null, said], said);
});

test("asks when more than one agent fits", () => {
  const two = [{name: "Elliot", runner: "a"}, {name: "Elliot", runner: "b"}, {name: "Mina"}];
  assert.deepEqual(routed("Elliot, stop the server", two), [["Elliot", "Elliot"], "stop the server"]);
  const near = [{name: "Marina"}, {name: "Mariam"}, {name: "Bo"}];
  assert.deepEqual(routed("Marian, hello", near), [["Mariam", "Marina"], "hello"]);
  assert.deepEqual(routed("Marina, hello", near), ["Marina", "hello"]);
});

test("commands are whole turns", () => {
  for (const [said, want] of [["Stop.", "stop agent"], ["Never mind!", "stop agent"], ["그만해.", "stop agent"], ["멈춰 주세요", "stop agent"],
    ["Be quiet.", "stop speaking"], ["조용히 해 줘.", "stop speaking"], ["Say that again?", "say again"], ["다시 말해줘", "say again"],
    ["Stop the server.", null], ["Cancel the last commit", null], ["그만두는 방법을 알려 줘", null], ["Repeat that test ten times", null], ["", null]]) {
    assert.equal(command(said), want, said);
  }
});

test("the app's own words", () => {
  const spoken = "All forty tests pass. I changed two files, and nothing else needs your attention.";
  for (const said of ["All forty tests pass.", "I change two files and nothing else", "Nothing else needs your attention"]) assert.ok(isEcho(said, spoken), said);
  for (const said of ["Yes", "Pass", "Which two files did you change?", "All forty tests pass, great, now push it", "No, wait", ""]) assert.ok(!isEcho(said, spoken), said);
  assert.ok(isEcho("테스트가 모두 통과했습니다", "네, 테스트가 모두 통과했습니다. 파일 두 개를 고쳤어요."));
  assert.ok(!isEcho("그 파일을 보여 줘", "네, 테스트가 모두 통과했습니다. 파일 두 개를 고쳤어요."));
  assert.ok(!isEcho("anything", ""));
});
