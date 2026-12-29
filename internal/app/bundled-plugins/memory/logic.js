// The desktop reads mygoStartup before launching Node. No JavaScript runs
// on a keystroke and no file names or chat text enter the plugin VM.
globalThis.__np = {};
