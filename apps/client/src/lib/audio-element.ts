/** createAudio makes an element whose sound can be passed through Web Audio. */
export function createAudio(): HTMLAudioElement {
  const audio = new Audio();
  // Web Audio hears a stream from another origin only when it was fetched with CORS.
  audio.crossOrigin = 'anonymous';
  return audio;
}
