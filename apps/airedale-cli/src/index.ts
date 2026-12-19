#!/usr/bin/env node
import { createTicketExample } from '@airedale/airedale-client'

console.log(JSON.stringify({
  service: 'Airedale',
  operationId: 'createTicket',
  example: createTicketExample,
}, null, 2))
