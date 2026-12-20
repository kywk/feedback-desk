import { createApp } from 'vue'
import { createTicketExample } from '@airedale/collie-client'
import { TicketPreview } from '@airedale/ui'
import '@airedale/ui/style.css'

createApp(TicketPreview, { service: 'Collie', ticket: createTicketExample }).mount('#app')
