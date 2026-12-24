// The few things a person can say to the app itself. Each must be the whole
// turn, so "stop the server" is still a request.
import {words} from "./words.mjs";

const commands = {
  "stop agent": ["stop", "stop it", "stop working", "stop please", "please stop", "cancel", "cancel that", "cancel it", "never mind", "nevermind", "abort",
    "멈춰", "멈춰 줘", "멈춰줘", "멈춰 주세요", "중지", "중지해", "중지해 줘", "중지해 주세요", "그만", "그만해", "그만해 줘", "취소", "취소해", "취소해 줘", "취소해 주세요", "됐어",
    "arrête", "arrête-toi", "arrêtez", "annule", "annulez", "stopp", "halt", "anhalten", "abbrechen", "hör auf", "para", "detente", "detén", "cancela", "cancelar", "fermati", "ferma", "annulla", "pare", "pare com isso", "cancele", "zastav", "zastavit", "zruš to", "přestaň", "стоп", "остановись", "останови", "отмена", "отмени", "зупинись", "зупини", "скасуй", "скасувати", "توقف", "قف", "إلغاء", "ألغ", "بایست", "متوقف شو", "لغو", "لغو کن", "रुको", "रुक जाओ", "रद्द करो", "बंद करो", "停", "停止", "停下", "取消"],
  "stop speaking": ["quiet", "be quiet", "stop talking", "stop speaking", "silence", "shh", "hush", "shut up",
    "조용", "조용히", "조용히 해", "조용히 해 줘", "조용히 해 주세요", "그만 말해", "말하지 마",
    "silence s'il te plaît", "tais-toi", "taisez-vous", "ruhe", "sei still", "leise", "silencio", "cállate", "silenzio", "zitto", "silêncio", "fique quieto", "ticho", "buď zticha", "тихо", "замолчи", "тиша", "замовкни", "اسكت", "صمت", "ساکت", "ساکت باش", "चुप", "चुप रहो", "安静", "别说了"],
  "say again": ["say that again", "say it again", "repeat that", "repeat", "again please", "pardon", "what did you say",
    "다시 말해 줘", "다시 말해줘", "다시 말해 주세요", "다시 한 번", "다시 한번", "뭐라고", "뭐라고 했어",
    "répète", "répétez", "répète ça", "wiederhole das", "noch einmal", "sag das noch mal", "repite", "repítelo", "otra vez", "ripeti", "ripetilo", "repita", "repete", "de novo", "zopakuj to", "ještě jednou", "повтори", "ещё раз", "повтори ще раз", "ще раз", "كرر", "أعد", "مرة أخرى", "دوباره بگو", "تکرار کن", "फिर से कहो", "दोबारा बोलो", "再说一遍", "重复一遍"],
};

const byWords = new Map(Object.entries(commands).flatMap(([name, all]) => all.map((c) => [words(c).join(""), name])));

// Spaces don't count, because Korean spacing varies.
export const command = (text) => byWords.get(words(text).join("")) ?? null;
