# Checks that need a person

Tests cover the rest. These need a voice, ears, or a second computer. Write what you find in the issue named, or just tell the agent that works on Shotcaller. Never put recordings or real transcripts in the repository.

Before you start: Earshot and Mouthpiece run, and Settings says "Works" for both.

## About 10 minutes, on one Mac

| | Do this | It should | Issue |
|---|---|---|---|
| 1 | Use the Mac's own speakers. Select **Run check** in the developer window (Settings → About) | Pass, and show the two sound levels with echo cancellation on and off | #0001 |
| 2 | Select **Start listening**, and ask something short in English, then in Korean | Speak both answers without another click. The times are in the developer window | #0001 |
| 3 | Set **Send after** to 2 seconds, say "Take the first file and", wait one second, and finish the sentence | Send one request, with both parts | #0012, #0039 |
| 3b | Set it back to 0.25 seconds, and say a normal request | Send it almost at once, and not in the middle of a sentence | #0039 |
| 3c | Turn off **Send by itself when I stop speaking**, select **Start listening**, speak with long pauses, and select **Stop and send** | Send one request, only then | #0039 |
| 4 | Answer a question of the agent with only "yes", then with "네" | Hear both | #0012 |
| 5 | Stay quiet during ten spoken answers, on speakers | Never hear itself: no request that you did not make | #0012 |
| 6 | Type, cough and put a cup down while it listens | Send nothing | #0012 |
| 7 | With a headset, choose **Always on, with a headset** in Settings and talk over an answer | Stop speaking within about half a second | #0012 |
| 8 | Choose **Only while I hold a button**, press, and speak at once | Keep the first word | #0014 |
| 9 | Close the window, and have a short conversation from the menu bar | Work as with the window open | #0023 |

## When there is time

| Do this | It should | Issue |
|---|---|---|
| Put the Mac to sleep during a long request, and wake it after a few minutes | Show or speak the answer, once | #0017 |
| Pair a runner on another computer, following [runner.md](runner.md) only | Work without help | #0015, #0016 |
| Restart that computer, and sign in if it is a Mac | Have its agents back by itself | #0019 |
| Start the app with `--config` and a file in a new folder, and follow the guide in the app | Lead to a spoken request in a few minutes | #0021 |
| On a Mac that never had the speech servers, open the app and select **Set up on this Mac** | Install them, with a time left that is about right, and lead to a spoken request. Best on macOS 14 or 15, with 8 GB, or on a slow connection | #0041 |
| In a language other than English and Korean, that you speak well: ask something, let it work for a minute, say "stop", and make something fail | Sound right, and say nothing wrong or odd itself | #0042 |
| Turn on VoiceOver, make one request, allow a site, and go through the list of speech servers | Say each change once, and name every button | #0023, #0037 |

If a sentence is cut off, or a noise becomes a request, note which one, and roughly how loud the room was. The limits can be changed, but nobody has measured them with a real voice yet.
