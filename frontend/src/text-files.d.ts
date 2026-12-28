/** Files read as plain text in tests (`import x from './file' with { loader: 'text' }`). */
declare module '*.webmanifest' {
  const text: string;
  export default text;
}
declare module '*.conf' {
  const text: string;
  export default text;
}
