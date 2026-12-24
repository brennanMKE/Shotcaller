// Which language a text is in, for the voice.

// What both speech servers know, and what the person speaks: as they chose, or
// as Earshot heard it last.
const now = {known: ["en", "ko"], chosen: "", heard: ""};
export const know = (languages) => { if (languages.length) now.known = languages; };
export const speaks = (language) => { now.chosen = language; };
export const heard = (language) => { now.heard = language || now.heard; };

// Languages in Latin letters, by short words that are common in them. A word
// that several share counts for each.
const common = Object.fromEntries(Object.entries({
  en: "the and is of to in that it was for with this are you not have all there",
  fr: "le la les et est des une dans que pour pas sur avec vous ce il ne sont du au",
  de: "der die das und ist nicht ein eine mit für auf den im es sind zu von alle ich sie",
  es: "el la los las y es de que en una un por con para no se son está todas todos",
  it: "il lo la gli e è di che in una un per con non sono del della tutti tutte ho",
  pt: "o a os as e é de que em uma um por com para não são do da todos todas foi",
  cs: "a je v na se že to s z do pro jsou není byl jsem všechny ale jako který",
}).map(([language, list]) => [language, new Set(list.split(" "))]));

function guess(text) {
  if (/[\uac00-\ud7a3]/.test(text)) return "ko"; // also among other letters
  const count = (letters) => text.match(letters)?.length ?? 0;
  const latin = count(/\p{Script=Latin}/gu);
  if (count(/\p{Script=Cyrillic}/gu) > latin) return /[іїєґ]/i.test(text) ? "uk" : "ru";
  if (count(/\p{Script=Arabic}/gu) > latin) return /[پچژگیک]/.test(text) ? "fa" : "ar";
  if (count(/\p{Script=Devanagari}/gu) > latin) return "hi";
  // A Chinese character says more than a Latin letter. Kana means Japanese.
  if (count(/\p{Script=Han}/gu) * 3 > latin && !/[\u3040-\u30ff]/.test(text)) return "zh";
  const words = text.toLowerCase().match(/\p{L}+/gu) ?? [];
  const points = (language) => words.filter((w) => common[language].has(w)).length;
  const mine = [now.chosen, now.heard].find((language) => common[language]) ?? "en";
  // The person's language wins a tie, and what has no such words at all.
  return Object.keys(common).filter((l) => now.known.includes(l)).reduce((best, l) => points(l) > points(best) ? l : best, mine);
}

export function language(text) {
  const found = guess(text);
  return now.known.includes(found) ? found : "en";
}

// The name of a language, in that language and in English.
export function languageName(code) {
  const name = (into) => { try { return new Intl.DisplayNames([into], {type: "language"}).of(code); } catch { return code; } };
  const [own, english] = [name(code), name("en")];
  return own.toLowerCase() === english.toLowerCase() ? english : `${english} (${own})`;
}
