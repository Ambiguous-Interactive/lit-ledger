export const cliArgv = (argv = process.argv) => argv;

export const cliArgs = (argv = cliArgv()) => argv.slice(2);
