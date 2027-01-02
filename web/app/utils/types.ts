// The shapes the API returns. Money is always a whole number of kopecks.

export interface Organizer {
  id: string
  slug: string
  name: string
  description: string
  contact_email: string
  accent: string
  status: 'pending' | 'active' | 'blocked'
  fee_bps: number
  iban: string
  created_at: string
}

export interface PublicOrganizer {
  id: string
  slug: string
  name: string
  description: string
  accent: string
  url: string
}

export interface Site {
  kind: 'root' | 'organizer'
  organizer?: PublicOrganizer
}

export interface User {
  id: string
  email: string
  name: string
  platform_role: 'admin' | 'support' | null
}

export type Role = 'owner' | 'manager' | 'checker'

export interface Membership extends Organizer {
  role: Role
  url: string
}

export interface EventItem {
  id: string
  organizer_id: string
  slug: string
  title: string
  summary: string
  description: string
  category: string
  venue: string
  city: string
  starts_at: string
  ends_at: string | null
  cover: string
  status: 'draft' | 'published' | 'cancelled'
}

export interface EventCard extends EventItem {
  organizer_slug: string
  organizer_name: string
  organizer_accent: string
  price_from: number | null
  left: number
}

export interface PublicType {
  id: string
  name: string
  description: string
  price: number
  available: number
  max_per_order: number
  sales_end: string | null
  on_sale: boolean
  seated: boolean // sold by seat, on the map of the hall
}

export interface TicketType {
  id: string
  event_id: string
  name: string
  description: string
  price: number
  capacity: number
  sold: number
  held: number
  max_per_order: number
  sales_end: string | null
  position: number
  // Sold by seat: a zone of the hall the organizer has drawn.
  seated: boolean
}

export interface Seat {
  id: string
  type_id: string
  row: number
  number: number
  // Where the seat is drawn on the sheet of the hall.
  x: number
  y: number
  free?: boolean // the shop window tells only this
  status?: 'free' | 'held' | 'sold' // the cabinet sees more
}

export type OrderStatus = 'pending' | 'paid' | 'expired' | 'cancelled' | 'refunded'

export interface OrderItem {
  id: string
  ticket_type_id: string
  name: string
  unit_price: number
  quantity: number
}

export interface Order {
  id: string
  event_id: string
  number: string
  status: OrderStatus
  buyer_email: string
  buyer_name: string
  subtotal: number
  discount: number
  total: number
  fee: number
  expires_at: string
  paid_at: string | null
  created_at: string
}

export interface OrderRow extends Order {
  event_title: string
  tickets: number
}

export interface Ticket {
  id: string
  code: string
  type_name: string
  seat: string // "Ряд 3, місце 7", or empty
  status: 'valid' | 'used' | 'void'
  used_at: string | null
  url: string
}

export interface OrderView extends Order {
  items: OrderItem[]
  tickets: Ticket[]
  event: EventItem
  organizer: PublicOrganizer
  payment_failed: string
  refunding: boolean
}

export interface Problem {
  code: string
  message: string
  fields?: Record<string, string>
}
