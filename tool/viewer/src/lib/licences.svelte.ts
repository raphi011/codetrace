// The licences of what is in the page, which the build packs into it (see vite.config.ts). Unpacked when somebody asks.
class Licences {
  text = $state(''); open = $state(false);
  async show() {
    this.open = true; if (this.text) return;
    try {
      const b = Uint8Array.from(atob(document.getElementById('notices')?.textContent || ''), (c) => c.charCodeAt(0));
      this.text = await new Response(new Blob([b]).stream().pipeThrough(new DecompressionStream('gzip'))).text();
    } catch { this.text = 'They are in tool/viewer/dist/THIRD-PARTY-NOTICES.txt of codetrace: only a built page has them.'; }
  }
}
export const licences = new Licences();
