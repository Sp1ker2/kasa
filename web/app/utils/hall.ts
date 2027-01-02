// What the hall map and the hall editor share.

// The size of the sheet a hall is drawn on. The server has the same numbers.
export const HALL_WIDTH = 60
export const HALL_HEIGHT = 40

export interface Spot {
  type_id: string
  x: number
  y: number
}

export const cellKey = (x: number, y: number) => `${x},${y}`

// numberSeats gives every seat its row and number, exactly as the server
// does: rows of a zone are counted from the stage, seats in a row from
// the left, and an aisle does not break the count.
export function numberSeats(spots: Spot[]) {
  const labels = new Map<string, { row: number; number: number }>()
  const sorted = [...spots].sort((a, b) => (a.type_id < b.type_id ? -1 : a.type_id > b.type_id ? 1 : a.y - b.y || a.x - b.x))
  let row = 0
  let seat = 0
  sorted.forEach((s, i) => {
    const before = sorted[i - 1]
    if (!before || before.type_id !== s.type_id) [row, seat] = [1, 1]
    else if (before.y !== s.y) [row, seat] = [row + 1, 1]
    else seat++
    labels.set(cellKey(s.x, s.y), { row, number: seat })
  })
  return labels
}

// Each zone has its own colour, by its place in the list of ticket types.
export const zoneTone = (index: number) => (index % 4) + 1
