import * as webStreams from "node:stream/web";

function installGlobal(name: string, value: unknown): void {
  const target = globalThis as Record<string, unknown>;
  if (typeof target[name] !== "undefined") {
    return;
  }
  Object.defineProperty(target, name, {
    configurable: true,
    writable: true,
    value,
  });
}

installGlobal("ReadableStream", webStreams.ReadableStream);
installGlobal("TransformStream", webStreams.TransformStream);
installGlobal("WritableStream", webStreams.WritableStream);
