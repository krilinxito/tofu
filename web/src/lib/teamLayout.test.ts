import { describe, expect, it } from 'vitest'
import { clampPos, clampRect } from './teamLayout.svelte'

describe('teamLayout clamping', () => {
  it('keeps floating coordinates inside the viewport', () => {
    expect(clampPos({ x: -50, y: -20 }, 360, 200, 1280, 800)).toEqual({ x: 12, y: 12 })
    expect(clampPos({ x: 2000, y: 1500 }, 360, 200, 1280, 800)).toEqual({ x: 908, y: 588 })
    expect(clampPos({ x: 300, y: 200 }, 360, 200, 1280, 800)).toEqual({ x: 300, y: 200 })
  })

  it('clamps floating panel dimensions and position inside smaller viewports', () => {
    expect(clampRect({ x: 900, y: 700, w: 800, h: 600 }, 640, 480, 320, 220)).toEqual({
      x: 12,
      y: 12,
      w: 616,
      h: 456,
    })
  })
})
