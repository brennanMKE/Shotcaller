import assert from "node:assert/strict";
import {test} from "node:test";
import {heard, know, language, languageName, speaks} from "./language.mjs";
import {command} from "./commands.mjs";
import {phraseLanguage, phrases} from "./phrases.mjs";
import {sentences} from "./sentences.mjs";

const all = ["ar", "cs", "de", "en", "es", "fa", "fr", "hi", "it", "ko", "pt", "ru", "uk", "zh"];
const said = {
  en: "All the tests pass.", ko: "README를 고쳤어요", fr: "Tous les tests sont dans le dossier.", de: "Die Tests sind alle grün.", es: "Todas las pruebas están en la carpeta.",
  it: "Tutti i test sono nella cartella.", pt: "Todos os testes não estão na pasta.", cs: "Všechny testy jsou v pořádku.", ru: "Все тесты прошли.", uk: "Усі тести пройшли, є ще дві помилки.",
  ar: "نجحت كل الاختبارات.", fa: "همه تست‌ها با موفقیت گذشتند.", hi: "सभी टेस्ट पास हो गए।", zh: "所有测试都通过了。",
};

test("only English and Korean until the servers say more", () => {
  assert.equal(language(said.ko), "ko");
  assert.equal(language(said.fr), "en");
});

test("languages by their letters and words", () => {
  know(all);
  for (const [code, text] of Object.entries(said)) assert.equal(language(text), code, text);
  assert.equal(language("Fixed main_test.go"), "en");
  assert.equal(language("これはテストです"), "en"); // the voice has no Japanese
});

test("the person's language settles what the words don't", () => {
  heard("de");
  assert.equal(language("Fertig!"), "de");
  assert.equal(language("The tests are in the folder."), "en");
  speaks("fr");
  assert.equal(language("Fini !"), "fr");
  speaks(""); heard("en");
  assert.equal(language("Done!"), "en");
});

test("names", () => {
  assert.equal(languageName("en"), "English");
  assert.equal(languageName("ko"), "Korean (한국어)");
});

test("sentences end without a space in Chinese, and with other marks", () => {
  assert.deepEqual(sentences("所有的测试都已经顺利通过了，没有错误。我还修改了两个文件，请您检查一下。"), ["所有的测试都已经顺利通过了，没有错误。", "我还修改了两个文件，请您检查一下。"]);
  assert.deepEqual(sentences("क्या सभी टेस्ट ठीक से पास हो गए हैं। अब मैं फ़ाइल को फिर से देखता हूँ।").length, 2);
  assert.deepEqual(sentences("هل نجحت كل الاختبارات في المشروع؟ نعم، نجحت كلها بدون أخطاء.").length, 2);
});

test("the app says the same things in every language, and knows which it is", () => {
  assert.deepEqual(Object.keys(phrases).sort(), all);
  for (const [code, list] of Object.entries(phrases)) {
    assert.deepEqual(Object.keys(list), Object.keys(phrases.en), code);
    for (const [key, text] of Object.entries(list)) {
      assert.equal(phraseLanguage(text), code, text);
      assert.equal(text.includes("{name}"), ["from", "selected"].includes(key), text);
    }
  }
});

test("commands in other languages, but not requests that begin like them", () => {
  assert.deepEqual(["Arrête !", "Стоп.", "停止。", "रुको।", "Ruhe!", "再说一遍"].map(command), ["stop agent", "stop agent", "stop agent", "stop agent", "stop speaking", "say again"]);
  assert.deepEqual(["Arrête le serveur.", "Para el servidor", "停止服务器"].map(command), [null, null, null]);
});
