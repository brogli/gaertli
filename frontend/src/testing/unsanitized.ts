// Stands in for DOMPurify where happy-dom cannot run it faithfully:
// vi.mock('dompurify', () => import('@/testing/unsanitized')). sanitize
// parses html as the sanitizer would hand it on, minus the sanitizing.
export default {
  addHook(): void {},
  sanitize(html: string): DocumentFragment {
    const template = document.createElement('template')
    template.innerHTML = html
    return template.content
  },
}
