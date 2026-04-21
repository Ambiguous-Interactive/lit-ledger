import { setupServer } from "msw/node";
import { handlers } from "./msw-handlers";

// The MSW server ships default handlers covering the endpoints the app calls
// during a typical render (list/detail GETs, config, wizard, etc.). They
// return minimal-but-valid shapes so pages don't crash; they're NOT meant to
// simulate realistic data. Individual tests should override with
// `server.use(...)` when specific payloads or error responses are needed.
export const server = setupServer(...handlers);
