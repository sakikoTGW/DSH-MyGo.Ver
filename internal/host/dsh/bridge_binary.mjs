// Typed paths belong to the transport envelope, never to application values.
// Legacy JSON keeps undefined object fields absent and array slots null.
export function stringifyBridgeMessage(message) {
  if (message && typeof message === "object" && !Array.isArray(message) &&
      (Object.hasOwn(message, "binary") || Object.hasOwn(message, "undefined"))) {
    throw new TypeError("Bridge messages must not supply reserved typed metadata");
  }
  const paths = new WeakMap();
  const binary = [];
  const undefinedValues = [];
  const text = JSON.stringify(message, function (key, value) {
    const parent = paths.get(this);
    const path = parent === undefined ? [] : [...parent, key];
    const original = this[key];
    // Buffer.toJSON runs before a JSON replacer. Read the original property so
    // Buffer and Uint8Array share the same canonical, length-checked carrier.
    if (original instanceof Uint8Array) {
      binary.push({ path, type: "Uint8Array", encoding: "base64", byteLength: original.byteLength });
      return Buffer.from(original.buffer, original.byteOffset, original.byteLength).toString("base64");
    }
    if (path[0] === "value" && original === undefined && Object.hasOwn(this, key)) {
      undefinedValues.push({ path, type: "undefined" });
      // A root undefined result was historically exposed as JSON null by Call.
      // Other fields retain JSON.stringify's ordinary omit/null projection.
      return path.length === 1 ? null : undefined;
    }
    if (value !== null && typeof value === "object") paths.set(value, path);
    return value;
  });
  if (binary.length === 0 && undefinedValues.length === 0) return text;
  if (!message || typeof message !== "object" || Array.isArray(message)) {
    throw new TypeError("Typed bridge messages require an object envelope");
  }
  const metadata = [];
  if (binary.length > 0) metadata.push('"binary":' + JSON.stringify(binary));
  if (undefinedValues.length > 0) metadata.push('"undefined":' + JSON.stringify(undefinedValues));
  return text.slice(0, -1) + "," + metadata.join(",") + "}";
}
