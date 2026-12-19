#!/usr/bin/env node
import { createTicketExample } from '@airedale/collie-client'

console.log(JSON.stringify({
  service: 'Collie',
  operationId: 'createTicket',
  example: createTicketExample,
}, null, 2))
