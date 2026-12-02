// JSON log lines on stdout. Callers pass only safe fields: a URL's host, never its path, query or
// the page's content.
export type Fields = Record<string, string | number | boolean | undefined>;

export type Logger = {
  info(msg: string, fields?: Fields): void;
  warn(msg: string, fields?: Fields): void;
  error(msg: string, fields?: Fields): void;
};

export function jsonLogger(service: string, write: (line: string) => void = (l) => process.stdout.write(l)): Logger {
  const emit = (level: string, msg: string, fields?: Fields) => {
    write(JSON.stringify({ time: new Date().toISOString(), level, service, msg, ...fields }) + "\n");
  };
  return {
    info: (msg, fields) => emit("info", msg, fields),
    warn: (msg, fields) => emit("warn", msg, fields),
    error: (msg, fields) => emit("error", msg, fields),
  };
}

export const silentLogger: Logger = { info() {}, warn() {}, error() {} };
