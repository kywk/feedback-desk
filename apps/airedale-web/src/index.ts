import { createApp } from 'vue'
import { createTicketExample } from '@airedale/airedale-client'
import { TicketPreview } from '@airedale/ui'
import '@airedale/ui/style.css'

createApp(TicketPreview, { service: 'Airedale', ticket: createTicketExample }).mount('#app')
