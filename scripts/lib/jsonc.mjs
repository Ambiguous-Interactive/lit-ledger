export function stripJsoncComments(input) {
  let output = "";
  let index = 0;
  let inString = false;
  let quote = "";
  let escaped = false;

  while (index < input.length) {
    const char = input[index];
    const next = input[index + 1];

    if (inString) {
      output += char;
      if (escaped) {
        escaped = false;
      } else if (char === "\\") {
        escaped = true;
      } else if (char === quote) {
        inString = false;
      }
      index += 1;
      continue;
    }

    if (char === '"' || char === "'") {
      inString = true;
      quote = char;
      output += char;
      index += 1;
      continue;
    }

    if (char === "/" && next === "/") {
      output += "  ";
      index += 2;
      while (
        index < input.length &&
        input[index] !== "\n" &&
        input[index] !== "\r"
      ) {
        output += " ";
        index += 1;
      }
      continue;
    }

    if (char === "/" && next === "*") {
      output += "  ";
      index += 2;
      let closed = false;
      while (index < input.length) {
        if (input[index] === "*" && input[index + 1] === "/") {
          output += "  ";
          index += 2;
          closed = true;
          break;
        }
        output +=
          input[index] === "\n" || input[index] === "\r" ? input[index] : " ";
        index += 1;
      }
      if (!closed) {
        throw new SyntaxError("Unterminated block comment in JSONC input");
      }
      continue;
    }

    output += char;
    index += 1;
  }

  return output;
}

export function removeTrailingJsonCommas(input) {
  let output = "";
  let index = 0;
  let inString = false;
  let quote = "";
  let escaped = false;

  while (index < input.length) {
    const char = input[index];

    if (inString) {
      output += char;
      if (escaped) {
        escaped = false;
      } else if (char === "\\") {
        escaped = true;
      } else if (char === quote) {
        inString = false;
      }
      index += 1;
      continue;
    }

    if (char === '"' || char === "'") {
      inString = true;
      quote = char;
      output += char;
      index += 1;
      continue;
    }

    if (char === ",") {
      let nextIndex = index + 1;
      while (nextIndex < input.length && /\s/.test(input[nextIndex])) {
        nextIndex += 1;
      }
      if (input[nextIndex] === "}" || input[nextIndex] === "]") {
        index += 1;
        continue;
      }
    }

    output += char;
    index += 1;
  }

  return output;
}

export function parseJsonc(input) {
  return JSON.parse(removeTrailingJsonCommas(stripJsoncComments(input)));
}
