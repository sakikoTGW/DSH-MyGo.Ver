"use strict";
// `source` is the exact embedded official computation + FormatJS bundle.
// Keep its forced Intl and Number.prototype polyfills private. In particular,
// loading MyGo must not replace the official comparison renderer's Intl API.
const host = globalThis;
const scope = Object.create(null);
const HostNumber = host.Number;
function RuntimeNumber(...args) {
  if (new.target) return Reflect.construct(HostNumber, args, new.target);
  return HostNumber(...args);
}
Object.setPrototypeOf(RuntimeNumber, HostNumber);
RuntimeNumber.prototype = Object.create(HostNumber.prototype, {
  constructor: { value: RuntimeNumber, writable: true, configurable: true },
});
scope.Number = RuntimeNumber;
scope.Intl = {};
function execute(program, result) {
  const run = Function("globalThis", "self", "global", "Number", "Intl",
    program + (result ? "\n;return globalThis.__nativeComputed;" : ""));
  return run.call(scope, scope, scope, scope, RuntimeNumber, scope.Intl);
}
const api = execute(source, true);
return {
  api,
  loadLocale(program) { execute(program, false); },
};
