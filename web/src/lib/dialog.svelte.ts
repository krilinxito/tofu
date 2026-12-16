// In-app questions (Dialog.svelte) instead of the browser's confirm() and
// prompt(): they look like the rest of Tofu, carry the cat's face, and work
// the same in the browser, the desktop app and the phone.
import type { Mood } from './mood'

export interface Ask {
  title: string
  body?: string
  ok?: string // the confirming button's label; default "OK"
  cancel?: string
  danger?: boolean // the confirming button warns (stop, delete, forget)
  mood?: Mood
  /** Asks for a line of text, starting with this value. */
  input?: string
}

interface Open extends Ask {
  id: number
  done: (answer: string | null) => void
}

class Dialogs {
  current = $state<Open | null>(null)
  #n = 0

  /** Asks a yes/no question; true when the user confirms. */
  async confirm(a: Ask): Promise<boolean> {
    return (await this.#open({ ...a, input: undefined })) !== null
  }

  /** Asks for a line of text; null when the user cancels. */
  text(a: Ask): Promise<string | null> {
    return this.#open({ ...a, input: a.input ?? '' })
  }

  /** Answers the open question (Dialog.svelte). */
  answer(value: string | null) {
    const c = this.current
    this.current = null
    c?.done(value)
  }

  #open(a: Ask): Promise<string | null> {
    this.current?.done(null) // a newer question replaces an unanswered one
    return new Promise((done) => (this.current = { ...a, id: ++this.#n, done }))
  }
}

export const dialog = new Dialogs()
