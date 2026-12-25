import { randomUUID } from "node:crypto";
import { stringifyBridgeMessage } from "./bridge_binary.mjs";

// stdout is a JSON-lines transport with a bounded frame size. A restored
// conversation can exceed that bound even though each event is ordinary, so
// carry large logical messages in consecutive frames without dropping history.
export function createBridgeOutput(stdout, { fragmentChars = 256 * 1024 } = {}) {
  if (!Number.isSafeInteger(fragmentChars) || fragmentChars < 2) throw new RangeError("fragmentChars must be at least two");
  let tail = Promise.resolve();
  const write = (line) => new Promise((resolve, reject) => {
    stdout.write(line + "\n", (error) => error ? reject(error) : resolve());
  });
  return function emit(value) {
    const next = tail.then(async () => {
      const text = stringifyBridgeMessage(value);
      if (text.length <= fragmentChars) return write(text);
      const id = randomUUID();
      let index = 0;
      for (let start = 0; start < text.length;) {
        let end = Math.min(start + fragmentChars, text.length);
        // Never split a UTF-16 surrogate pair: separately decoding each JSON
        // fragment would otherwise replace an emoji with two U+FFFD characters.
        const last = text.charCodeAt(end - 1);
        if (end < text.length && last >= 0xD800 && last <= 0xDBFF) end--;
        await write(JSON.stringify({ kind: "multipart", id, index: index++, last: end === text.length, data: text.slice(start, end) }));
        start = end;
      }
    });
    // Retain the first failed write for subsequent callers; never silently
    // acknowledge output after the pipe or serialization has failed.
    tail = next;
    return next;
  };
}
