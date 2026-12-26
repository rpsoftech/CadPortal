/** Files read as plain text (`import x from './file' with { loader: 'text' }`), e.g. the app manifest in a test. */
declare module '*.webmanifest' {
  const text: string;
  export default text;
}
