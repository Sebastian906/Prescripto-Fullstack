# Architecture Design - Prescripto

## Table of Contents

- [Executive Summary](#executive-summary)
- [Architecture Overview](#architecture-overview)
- [Service-Oriented Architecture (SOA)](#service-oriented-architecture-soa)
- [Services Identification](#services-identification)
- [Communication Patterns](#communication-patterns)
- [Data Flow Architecture](#data-flow-architecture)
- [Service Dependencies](#service-dependencies)
- [Technology Choices](#technology-choices)
- [Scalability Strategy](#scalability-strategy)
- [High Availability](#high-availability)
- [Security Architecture](#security-architecture)
- [Performance Considerations](#performance-considerations)
- [ADR-01: Hybrid SOA stays](#adr-01-hybrid-soa-stays)
- [Future Extensibility](#future-extensibility)

## Executive Summary

Prescripto implements a **hybrid Service-Oriented Architecture (SOA)** that combines a modular monolithic backend with independent microservices. This approach provides the benefits of both monolithic systems (simplicity, ease of development) and microservices (scalability, independence) while maintaining clear service boundaries.

The architecture is designed to:
- Support independent scaling of different business functionalities
- Enable separate deployment of non-coupled services
- Provide clear contracts between services via APIs
- Facilitate team collaboration and ownership
- Ensure data consistency across the system
- Maintain backward compatibility

## Architecture Overview

### High-Level System Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         CLIENT LAYER                            │
├───────────────────┬──────────────────┬──────────────────────────┤
│   React Frontend  │   Vue Admin      │     Chat Widget          │
│   (SPA)           │   (SPA)          │     (WebSocket)          │
└────────┬──────────┴────────┬─────────┴──────────┬───────────────┘
         │                   │                    │
         └───────────────────┼────────────────────┘
                             │
                    ┌────────▼────────┐
                    │   API Gateway   │
                    │  (NestJS)       │
                    └────────┬────────┘
                             │
         ┌───────────────────┼──────────────────┬─────────────────┐
         │                   │                  │                 │
    ┌────▼─────┐   ┌─────────▼───────┐   ┌──────▼────┐   ┌────────▼───────┐
    │ Auth     │   │ User Profile    │   │ Doctor    │   │ Appointment    │
    │ Service  │   │ Service         │   │ Service   │   │ Service        │
    └────┬─────┘   └────────┬────────┘   └─────┬─────┘   └────────┬───────┘
         │                  │                  │                  │
    ┌────▼──────────────────▼──────────────────▼──────────────────▼──┐
    │            Shared Infrastructure Layer                         │
    │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐          │
    │  │   Database   │  │  Cloudinary  │  │    Stripe    │          │
    │  │   (MongoDB)  │  │   (CDN)      │  │   (Payment)  │          │
    │  └──────────────┘  └──────────────┘  └──────────────┘          │
    │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐          │
    │  │  Nodemailer  │  │    Cache     │  │    Logging   │          │
    │  │   (Email)    │  │   (Redis*)   │  │   (Service)  │          │
    │  └──────────────┘  └──────────────┘  └──────────────┘          │
    └────────────────────────────────────────────────────────────────┘
         │
         └─────────────────────────────────────────────────────────┐
                                                                   │
                        ┌──────────────────────┐                   │
                        │  Chat Microservice   │                   │
                        │  (Go + Echo)         │                   │
                        │  - WebSocket Server  │                   │
                        │  - Message Storage   │                   │
                        │  - Bot Logic         │                   │
                        └──────────────────────┘                   │
                                     │                             │
                        ┌────────────▼───────────┐                 │
                        │  MongoDB (Chat DB)     ├─────────────────┘
                        └────────────────────────┘
```

![Software Architecture Diagram](./images/architecture-diagram.svg)

### Architectural Layers

1. **Client Layer**
   - React SPA (Patient Interface)
   - Vue SPA (Admin Dashboard)
   - Chat Widget (Real-time Communication)

2. **API Gateway Layer**
   - NestJS REST API
   - Request routing and authentication
   - Response aggregation and transformation

3. **Service Layer**
   - Modular services (Users, Doctors, Appointments, etc.)
   - Business logic encapsulation
   - Service-to-service communication

4. **Data Access Layer**
   - MongoDB (primary data store)
   - PostgreSQL (migration and analytics)
   - Third-party services (Stripe, Cloudinary)

5. **Microservice Layer**
   - Chat Service (Go)
   - Independent WebSocket server
   - Asynchronous messaging

![UML Class Diagram](./images/uml-class-diagram.svg)

## Service-Oriented Architecture (SOA)

### SOA Principles Applied

#### 1. **Service Contracts**
Each service exposes well-defined interfaces (REST APIs):

```
Users Service Contract:
├── POST /api/users/register
├── POST /api/users/login
├── GET /api/users/:id
├── PUT /api/users/:id
└── DELETE /api/users/:id

Doctors Service Contract:
├── GET /api/doctors
├── GET /api/doctors/:id
├── POST /api/doctors (admin)
├── PUT /api/doctors/:id (admin)
└── DELETE /api/doctors/:id (admin)

Appointments Service Contract:
├── POST /api/appointments
├── GET /api/appointments/user/:userId
├── GET /api/appointments/doctor/:doctorId
├── PUT /api/appointments/:id/cancel
└── PUT /api/appointments/:id/complete
```

#### 2. **Loose Coupling**
Services interact through well-defined APIs, not directly accessing each other's data:

```typescript
// Bad: Direct database access (Tight coupling)
const user = User.findById(userId);
const doctorDirect = Doctor.findById(doctorId);

// Good: Service API call (Loose coupling)
const doctorData = await doctorsService.getDoctorById(doctorId);
const userData = await usersService.getUserProfile(userId);
```

#### 3. **High Cohesion**
Related functionality is grouped within services:

```
Users Service (High Cohesion)
├── User registration
├── User authentication
├── User profile management
└── User data validation

Appointments Service (High Cohesion)
├── Appointment booking
├── Appointment scheduling
├── Appointment status tracking
└── Slot management
```

#### 4. **Stateless Services**
Each service request contains all necessary context:

```typescript
// Stateless: All context in request
@Post('appointments')
bookAppointment(
  @Body() dto: CreateAppointmentDto,
  @Req() req: Request
) {
  const userId = req.user.id; // From JWT token
  // Service doesn't maintain session state
}
```

#### 5. **Service Registry**
All services are discoverable through the NestJS module system:

```typescript
@Module({
  imports: [
    UsersModule,
    DoctorsModule,
    AppointmentsModule,
    WaitlistModule,
    SpecialitiesModule,
    SchedulingModule,
    ReportsModule,
  ]
})
export class AppModule {}
```

### SOA Benefits in Prescripto

| Benefit | Implementation |
|---------|----------------|
| **Independent Development** | Teams can work on different services simultaneously |
| **Scalability** | Critical services (Appointments) scale independently |
| **Technology Flexibility** | Chat service in Go (different tech stack) |
| **Reusability** | Services expose APIs usable by multiple clients |
| **Maintainability** | Clear service boundaries reduce complexity |
| **Fault Isolation** | Service failures don't cascade to entire system |

## Services Identification

### Business Domain Services

#### 1. **Authentication Service**
**Responsibility**: User identity verification and token management

```
Operations:
├── User registration
├── Email/password validation
├── OAuth integration
├── JWT token generation
├── Password reset
└── Token validation

Dependencies:
├── Users Service (for user data)
├── Email Service (for password reset)
└── External: Google, Facebook, Microsoft, Twitter OAuth

API Contract:
├── POST /auth/register
├── POST /auth/login
├── GET  /auth/{google|facebook|microsoft|twitter}
├── GET  /auth/{google|facebook|microsoft|twitter}/callback
├── POST /auth/request-password-reset
├── POST /auth/reset-password
└── POST /auth/direct-reset-password
```

#### 2. **Users Service**
**Responsibility**: Patient/client user management

```
Operations:
├── User profile CRUD
├── Personal information management
├── Address management
├── Profile picture upload
└── User data validation

Dependencies:
├── Cloudinary Service (image storage)
├── Authentication Service (user permissions)
└── Database (User collection)

API Contract:
├── GET /api/users/:id
├── PUT /api/users/:id
├── GET /api/users (admin)
├── DELETE /api/users/:id (admin)
└── POST /api/users/:id/upload-photo
```

![Patient Use Cases Diagram](./images/patient-case.svg)

#### 3. **Doctors Service**
**Responsibility**: Healthcare professional management

```
Operations:
├── Doctor registration
├── Doctor profile management
├── Speciality assignment
├── Availability management
├── Slot booking/release
├── Doctor authentication

Dependencies:
├── Specialities Service
├── Scheduling Service
├── Cloudinary Service (profile pictures)
├── Authentication Service
└── Database (Doctor collection)

API Contract:
├── GET /api/doctors (list)
├── GET /api/doctors/:id
├── GET /api/doctors/speciality/:speciality
├── POST /api/doctors (admin)
├── PUT /api/doctors/:id (admin)
├── DELETE /api/doctors/:id (admin)
├── PATCH /api/doctors/change-availability/:id
├── GET /api/doctors/appointments (for doctor)
├── PATCH /api/doctors/complete-appointment
└── PATCH /api/doctors/cancel-appointment
```

#### 4. **Appointments Service**
**Responsibility**: Core appointment booking and management

![Appointment Flow Diagram](./images/appointment-flow.svg)

```
Operations:
├── Appointment creation
├── Appointment scheduling
├── Appointment cancellation
├── Appointment completion
├── Appointment status tracking
├── Payment processing

Dependencies:
├── Users Service (user data)
├── Doctors Service (doctor availability)
├── Scheduling Service (slot validation)
├── Stripe Service (payment processing)
├── Reports Service (metrics)
└── Database (Appointment collection)

API Contract:
├── POST /api/appointments (create)
├── GET /api/appointments/user/:userId
├── GET /api/appointments/doctor/:doctorId
├── PUT /api/appointments/:id/cancel
├── PUT /api/appointments/:id/complete
└── GET /api/appointments/:id (details)
```

#### 5. **Specialities Service**
**Responsibility**: Medical specialty management

```
Operations:
├── Speciality CRUD
├── Doctor-speciality associations
├── Speciality filtering

Dependencies:
├── Doctors Service
└── Database (Specialities collection)

API Contract:
├── GET /api/specialities
├── POST /api/specialities (admin)
├── PUT /api/specialities/:id (admin)
└── DELETE /api/specialities/:id (admin)
```

#### 6. **Scheduling Service**
**Responsibility**: Appointment slot management

```
Operations:
├── Slot generation
├── Slot validation
├── Slot booking
├── Slot release/cancellation
├── Availability calculation

Dependencies:
├── Doctors Service
├── Database (slot data)
└── Cache (optional, for performance)

API Contract:
├── GET /api/scheduling/slots/:doctorId/:date
├── POST /api/scheduling/book-slot
├── DELETE /api/scheduling/release-slot/:slotId
└── GET /api/scheduling/availability/:doctorId
```

#### 7. **Admin Service**
**Responsibility**: System administration and analytics

```
Operations:
├── System metrics aggregation
├── Appointment statistics
├── Revenue tracking
├── User analytics
├── Doctor performance analysis
├── System configuration

Dependencies:
├── Users Service
├── Doctors Service
├── Appointments Service
├── Reports Service
└── Database (all collections)

API Contract:
├── GET /api/admin/analytics
├── GET /api/admin/appointments/stats
├── GET /api/admin/users/stats
├── GET /api/admin/revenue
├── GET /api/admin/doctors/performance
└── GET /api/admin/specialities
```

### Feature Store (icebox, not built)

Status: design only. No code, no collection, no scheduler.

Trigger (all of the following, before any work):
- signed `ml/registry/metrics.json` with `holdout.logistic.auc >= 0.70`
- real `appointments` > 100k (`isSynthetic: { $ne: true }`)

Both are required; neither substitutes for the other. Nightly `pnpm ml:predict`
runtime is recorded as an observation, not as a trigger.

Shape if it ever fires: Mongo `$match`/`$project` + per-patient `$group` →
one feature doc per appointment per night → batch scoring with the existing
`score.ts` artifact. The pipeline feeds the TS feature builder; it does not
reimplement `deriveLabel` (`ml-serving/features/feature-engineering.ts`).

Rejected: Spark/MapReduce. The aggregation pipeline is the parallelism at this
volume; a cluster for a single-digit-second job is pure overhead. No revisit
without evidence (>10M rows or genuinely distributed joins).

Reminder: external datasets in `ml/data/` never count toward the trigger.

#### 8. **Reports Service**
**Responsibility**: Report generation and data export

```
Operations:
├── Appointment reports
├── Revenue reports
├── Doctor performance reports
├── User activity reports
├── Export to PDF
├── Export to Excel

Dependencies:
├── Appointments Service
├── Doctors Service
├── Users Service
├── jsPDF library (PDF generation)
├── XLSX library (Excel generation)
└── Database (data retrieval)

API Contract:
├── POST /api/reports/appointments-report
├── POST /api/reports/revenue-report
├── POST /api/reports/doctor-performance
├── POST /api/reports/export-pdf
└── POST /api/reports/export-excel
```

#### 9. **Chat Microservice** (Independent Service)
**Responsibility**: Real-time messaging and support

```
Operations:
├── WebSocket connection management
├── Message routing
├── Assistant mode (AI)
├── Support mode (admin contact)
├── Message persistence
├── User session management

Dependencies:
├── MongoDB (message storage)
├── JWT (authentication)
└── External (optional AI service)

API Contract:
├── WebSocket /ws/connect
├── Message events (send, receive)
├── Room management
└── User authentication
```

![Chatbot Use Cases Diagram](./images/chatbot-case.svg)

#### 9.1 Intent classification (A-04)

- Keyword rules remain the fallback in `chat/internal/bot/engine.go` (`classify`).
- Optional embedding-first path (`CHAT_INTENT_EMBED_ENABLED`, default `false`): exact commands and explicit `contact_admin` handoffs stay deterministic; PII is redacted with `rag.Redact` before one OpenAI-compatible `POST /embeddings` per non-exact message, cosine to per-intent prototypes built from synthetic anchors (`intent_embed_assets/anchors.json`), threshold `CHAT_INTENT_EMBED_THRESHOLD` (default `0.695`). Below threshold falls back to the keyword path.
- Monthly cap ledger in `intent_embed_usage` (Mongo), kill switch `CHAT_INTENT_KILL_SWITCH`, rollback = flag `false`.
- No user chat content is used as training data; no `content` is logged.
- Details: `docs/CHAT-INTENT.md`.

### Infrastructure Services

#### 10. **Cloudinary Service**
- Image upload and storage
- CDN distribution
- Image optimization

#### 11. **Stripe Service**
- Payment processing
- Transaction management
- Billing

![Payment Sequence Diagram](./images/payment-sequence.svg)

#### 12. **Email Service (Nodemailer)**
- Password reset emails
- Appointment confirmations
- System notifications

#### 13. **Authentication Guard Service**
- JWT validation
- Route protection
- Role-based access control

## Communication Patterns

### Synchronous Communication (HTTP/REST)

**Use Case**: Direct request-response interactions

```
Component A (Frontend)
    │
    │ HTTP GET /api/doctors
    ▼
NestJS Controller
    │
    │ Routes to Service
    ▼
Doctors Service
    │
    │ Query Database
    ▼
MongoDB (Doctors Collection)
    │
    │ Returns data
    ▼
Doctors Service
    │
    │ Formats response
    ▼
NestJS Controller
    │
    │ HTTP 200 + Data
    ▼
Component A (Frontend)
```

**Example Flow: Book Appointment**

```
1. Frontend sends POST /api/appointments
   └─ Body: { userId, doctorId, date, time }

2. Appointments Controller receives request
   └─ Validates DTO

3. Appointments Service processes:
   ├─ Calls Scheduling Service to validate slot
   ├─ Calls Doctors Service to get doctor details
   ├─ Calls Users Service to get user details
   ├─ Processes Stripe payment
   └─ Creates appointment in database

4. Returns confirmation to Frontend
   └─ Status: 201 Created + Appointment data
```

### Asynchronous Communication (WebSocket)

**Use Case**: Real-time messaging and notifications

```
User (Frontend Chat Widget)
    │
    │ WebSocket Connect (ws://localhost:4000)
    ▼
Chat Microservice (Go)
    ├─ Authenticate user
    ├─ Create connection
    └─ Listen for messages
         │
         │ User sends message
         ▼
    Message Handler
         ├─ Validate message
         ├─ Route (Assistant or Support)
         ├─ Store in MongoDB
         └─ Send response
              │
              │ WebSocket message
              ▼
User (Frontend)
```

**Detailed Sequence Diagrams:**

![Appointment Sequence Diagram](./images/appointment-sequence.svg)

![Authentication Sequence Diagram](./images/auth-sequence.svg)

![Chat Sequence Diagram](./images/chat-sequence.svg)

### Event-Driven Architecture (Future)

**Current**: HTTP-based synchronous
**Future**: Could incorporate:
- Appointment confirmation events
- Payment status events
- Doctor availability changes
- Email notifications

```
Appointment Created Event
    │
    ├─ Trigger: Email Service (send confirmation)
    ├─ Trigger: Reports Service (update metrics)
    ├─ Trigger: Notifications Service (notify user)
    └─ Trigger: Chat Service (send confirmation)
```

## Data Flow Architecture

### Appointment Booking Flow (Detailed)

```
Step 1: User selects doctor and time
        ↓
Step 2: Frontend sends POST /api/appointments
        ├─ URL: /api/appointments
        ├─ Method: POST
        ├─ Header: Authorization: Bearer <token>
        └─ Body: {
             userId: "user123",
             doctorId: "doc456",
             slotDate: "2026-04-15",
             slotTime: "10:00"
           }
        ↓
Step 3: Appointments Controller validates request
        ├─ Validates DTO
        ├─ Validates JWT token
        └─ Extracts userId from token
        ↓
Step 4: Appointments Service processes booking
        ├─ Validate slot availability
        │  └─ Call Scheduling Service
        │     └─ Check slots_booked in Doctor
        │
        ├─ Retrieve user data
        │  └─ Call Users Service
        │     └─ Get User document
        │
        ├─ Retrieve doctor data
        │  └─ Call Doctors Service
        │     └─ Get Doctor document
        │
        ├─ Process payment
        │  └─ Call Stripe API
        │     └─ Charge card (amount: doctor.fees)
        │
        ├─ Create appointment
        │  └─ Save to Appointments collection
        │     {
        │       userId: "user123",
        │       docId: "doc456",
        │       slotDate: "2026-04-15",
        │       slotTime: "10:00",
        │       userData: {...},
        │       docData: {...},
        │       amount: 75,
        │       payment: true,
        │       isCompleted: false,
        │       cancelled: false
        │     }
        │
        ├─ Update doctor slots_booked
        │  └─ Add time slot to Doctor.slots_booked
        │
        └─ Send confirmation email
           └─ Call Email Service
              └─ Send via Nodemailer
        ↓
Step 5: Return response to Frontend
        └─ Status: 201 Created
           {
             success: true,
             data: appointment,
             message: "Appointment booked successfully"
           }
        ↓
Step 6: Frontend displays confirmation
        ├─ Show appointment details
        ├─ Show reference number
        └─ Redirect to My Appointments
```

### Search and Filter Flow

```
User searches for "cardiologists under $100"
    ↓
Frontend: GET /api/doctors?speciality=Cardiology&maxFees=100
    ↓
Doctors Controller routes to Doctors Service
    ↓
Doctors Service:
├─ Query MongoDB: { speciality: "Cardiology", fees: { $lte: 100 } }
│  ├─ Filter by speciality
│  ├─ Filter by fees
│  └─ Apply sorting/pagination
│
└─ Transform documents:
   ├─ Remove sensitive data (passwords)
   ├─ Add availability status
   └─ Format response
    ↓
Return to Frontend: Array of matching doctors
    ↓
Frontend renders doctor cards with:
├─ Name, specialty, qualifications
├─ Fees and ratings
├─ Availability status
└─ "Book Now" button
```

## Service Dependencies

### Dependency Graph

```
Frontend (React)
    ├─ Depends on: NestJS API
    └─ Endpoints needed:
       ├─ /auth/* (authentication)
       ├─ /api/doctors/* (search)
       ├─ /api/appointments/* (booking)
       ├─ /api/users/* (profile)
       └─ /api/specialities/* (filter options)

Admin Panel (Vue)
    ├─ Depends on: NestJS API
    └─ Endpoints needed:
       ├─ /auth/* (authentication)
       ├─ /api/admin/* (dashboards)
       ├─ /api/users/* (management)
       ├─ /api/doctors/* (management)
       ├─ /api/appointments/* (oversight)
       └─ /api/reports/* (generation)

Chat Widget (WebSocket)
    ├─ Depends on: Chat Microservice
    └─ Needs:
       ├─ WebSocket connection
       ├─ Authentication
       └─ Message routing

NestJS Backend
    ├─ Authentication Service
    │  ├─ Depends on: Users Service
    │  ├─ Depends on: OAuth Providers
    │  └─ Updates: User collection
    │
    ├─ Users Service
    │  ├─ Depends on: Cloudinary Service
    │  └─ Updates: User collection
    │
    ├─ Doctors Service
    │  ├─ Depends on: Specialities Service
    │  ├─ Depends on: Scheduling Service
    │  ├─ Depends on: Cloudinary Service
    │  └─ Updates: Doctor collection
    │
    ├─ Appointments Service
    │  ├─ Depends on: Users Service
    │  ├─ Depends on: Doctors Service
    │  ├─ Depends on: Scheduling Service
    │  ├─ Depends on: Stripe Service
    │  ├─ Depends on: Reports Service
    │  └─ Updates: Appointment collection
    │
    ├─ Scheduling Service
    │  ├─ Depends on: Doctors Service
    │  └─ Reads: Doctor collection
    │
    ├─ Admin Service
    │  ├─ Depends on: All other services
    │  └─ Reads: All collections
    │
    ├─ Reports Service
    │  ├─ Depends on: Appointment Service
    │  ├─ Depends on: Doctors Service
    │  └─ Reads: All collections
    │
    └─ Shared Infrastructure:
       ├─ Database Service (MongoDB)
       ├─ Cloudinary Service
       ├─ Stripe Service
       ├─ Email Service
       └─ Cache Service (optional)

Chat Microservice (Go)
    ├─ Depends on: MongoDB
    ├─ Depends on: JWT (Authentication)
    └─ Independent from: NestJS backend
```

### Service Interaction Matrix

| Service A | Calls | Service B | Purpose |
|-----------|-------|-----------|---------|
| Appointments | → | Users | Get user data for appointment |
| Appointments | → | Doctors | Get doctor availability |
| Appointments | → | Scheduling | Validate slot availability |
| Appointments | → | Stripe | Process payment |
| Appointments | → | Email | Send confirmation |
| Doctors | → | Specialities | Validate specialty |
| Doctors | → | Scheduling | Manage slots |
| Admin | → | All Services | Aggregate metrics |
| Reports | → | Appointments | Generate reports |
| Reports | → | Doctors | Performance data |
| Reports | → | Users | User analytics |
| Chat | ⟷ | None | Independent microservice |

## Technology Choices

### Why NestJS for Backend?

```
Requirements:
✓ Scalable Node.js framework
✓ TypeScript support
✓ Modular architecture built-in
✓ Dependency injection
✓ Decorator-based configuration
✓ Built-in validation (class-validator)
✓ Swagger/OpenAPI integration
✓ Strong community and ecosystem

NestJS provides:
├─ @Module() for service encapsulation
├─ @Controller() for HTTP endpoints
├─ @Injectable() for services
├─ Guards for authentication
├─ Interceptors for cross-cutting concerns
├─ Middleware support
└─ Exception filters
```

### Why Go for Chat Service?

```
Requirements:
✓ High-concurrency support
✓ Real-time WebSocket handling
✓ Low memory footprint
✓ Fast compilation
✓ Suitable for microservice

Go provides:
├─ Goroutines (lightweight concurrency)
├─ Echo framework (minimal, fast)
├─ Built-in WebSocket support
├─ Static binary compilation
├─ Easy deployment
└─ Excellent for I/O-bound workloads
```

### Why MongoDB?

```
Requirements:
✓ Semi-structured data (flexible schema)
✓ Horizontal scalability
✓ Real-time aggregation queries
✓ Good for appointments/slots data

MongoDB provides:
├─ Document-based storage
├─ Flexible schema evolution
├─ Built-in aggregation framework
├─ Replication and sharding
├─ Good tooling (MongoDB Compass)
└─ Mongoose ODM for Node.js
```

### Why React + Vue?

```
React (Frontend):
├─ Component-based
├─ Context API for state
├─ Large ecosystem
├─ Excellent for patient interface
└─ SEO-friendly with SSG

Vue (Admin):
├─ Easier learning curve
├─ Composition API
├─ Smaller bundle size
├─ Great for internal tools
└─ Good for admin dashboard
```

## Scalability Strategy

### Horizontal Scaling

**Backend Service Replication:**

```
                    ┌─ Load Balancer ─┐
                    │  (nginx/HAProxy)│
                    └────────┬────────┘
                             │
        ┌────────────────────┼────────────────────┐
        │                    │                    │
    ┌───▼──────┐         ┌───▼──────┐         ┌───▼──────┐
    │ Backend  │         │ Backend  │         │ Backend  │
    │ Instance │         │ Instance │         │ Instance │
    │ Port 3001│         │ Port 3002│         │ Port 3003│
    └──┬───────┘         └─┬────────┘         └─┬────────┘
       │                   │                    │
       └───────────────────┼────────────────────┘
                           │
                 ┌─────────▼──────────┐
                 │   MongoDB Replica  │
                 │     Set/Cluster    │
                 └────────────────────┘
```

**Frontend/Admin Deployment:**

```
Traditional CDN:
┌──────────────────────────────┐
│ CloudFront / Cloudflare      │
│ ├─ Edge locations globally   │
│ └─ Caches static assets      │
└──────────────────┬───────────┘
                   │
        ┌──────────┼──────────┐
        │          │          │
    ┌───▼──┐   ┌───▼──┐   ┌───▼──┐
    │ EU   │   │ US   │   │ASIA  │
    │ Edge │   │ Edge │   │ Edge │
    └──────┘   └──────┘   └──────┘
```

**Chat Service Scaling:**

```
Multiple Chat Instance:
                    ┌───────────────┐
                    │ Load Balancer │
                    │ (for WS)      │
                    └───────┬───────┘
                            │
        ┌───────────────────┼───────────────────┐
        │                   │                   │
    ┌───▼────┐           ┌──▼──┐            ┌───▼──┐
    │ Chat   │           │Chat │            │Chat  │
    │ Server1│           │ S2  │            │ S3   │
    │ :8001  │           │:8002│            │:8003 │
    └────────┘           └─────┘            └──────┘
        │                   │                   │
        └───────────────────┼───────────────────┘
                            │
                  ┌─────────▼────────┐
                  │ Message Queue    │
                  │ (RabbitMQ/Redis) │
                  └──────────────────┘
```

### Kubernetes activation bar (icebox — H-01b)

Status: **icebox, no manifests**. `k8s/` does not exist and must not be
created until this trigger fires. No Deployment/Service/Ingress YAML, Helm
chart or Kustomize overlay is authored before then.

**Depends on:** H-01a (single-replica service is stable, no open
correctness/incident debt) and H-04a (metrics exist and can prove the need).
H-04a is satisfied: Prometheus (`127.0.0.1:9090`) and Grafana
(`127.0.0.1:3001`) run under the `observability` compose profile, scraping
backend `:3000/metrics` and chat `:4000/metrics` every 15s. The trigger
still cannot fire until H-01a is stable.

**Trigger (any one, only after both dependencies are met):**

- **Second backend replica** — p95 HTTP latency above `200 ms` (the
  monitoring target in this doc) for 7 consecutive days under normal load,
  with vertical scaling, indexing and caching already tried. Measure with
  `histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket{job="backend"}[5m])))`
  from backend `GET /metrics` (`@prometheus-io/client`:
  `http_requests_total`, `http_request_duration_seconds`,
  `suggest_latency_seconds`, `mongo_errors_total`). Treat the threshold as
  a proposal and recalibrate it against the H-04a dashboard: its p95 panel
  covers `suggest_latency_seconds` only, so for all-request backend p95 use
  the filtered query above.
- **Independent chat scaling** — per ADR-01: sustained p95 WS latency
  breach with the backend idle, or `chat_hub_inbound_len` sustained above
  `150` for 2 minutes (warn band; the existing `ChatInboundBackpressure`
  rule in `alerts.yml` fires above `200` for 1m — drops start at
  `BackpressureThreshold = 200` in `chat/internal/socket/metrics.go`).
- **Backpressure drops** — any increase of
  `chat_hub_inbound_dropped_total{reason="backpressure"}`, even if
  `chat_hub_inbound_len` plateaus at `200`; the `ChatInboundBackpressure`
  rule also fires on the drop rate.
- **Team split or multi-tenant isolation** — a documented need to
  deploy/own services independently.

**Prerequisite before a second backend replica:** cache
(`backend/src/shared/cache/cache.service.ts`) and throttler storage are
in-memory per process. Two backend replicas without a shared store (Redis,
Phase 4) mean per-instance caches and per-instance rate limits; either
accept that degradation explicitly or land the shared store first.

**Scope sketch (if and only if the trigger fires):**

- **Deployment** — stateless backend (NestJS) and chat (Go) containers, env
  from ConfigMap/Secret, readiness from `GET /health` (chat) and
  `GET /api/health` (backend), no persistent volumes.
- **Service** — internal ClusterIP per workload; chat is a separate
  Deployment/Service that scales independently of the backend.
- **Ingress** — TLS termination; preserves the `/api` prefix, Swagger at
  `/api/docs`, WS routes (`/ws/chat`, `/ws/admin/:conversationId`),
  `X-Request-Id`/`Retry-After`, CORS allowlists (`CORS_ORIGINS`,
  `CHAT_ALLOWED_ORIGINS`) and `rawBody: true` for Stripe.
- **MongoDB** — managed Mongo Atlas (replica set) via `MONGODB_URI`. No
  self-hosted stateful Mongo in-cluster, no StatefulSets for databases.
- **Frontend/Admin** — static `dist/` builds served from CDN/object
  storage, outside the cluster.

**Out of scope until Phase 4:** Redis, queues, outbox worker
(`docs/NOTIFICATIONS.md`, "pre-worker") and realtime push. H-01b adds no
`k8s/*` YAML. CI has no deploy job today.

### CD pipeline activation bar (icebox — H-04b)

Status: **icebox, no pipeline**. `.github/workflows/cd.yml` does not exist
and must not be created until this trigger fires. No deploy workflow,
registry push, or release automation is authored before then. Manual
versioned deploys per package stay the only release path.

**Depends on:** H-01a (single-replica service stable, no open
correctness/incident debt), H-04a (metrics and dashboard exist to prove the
need — satisfied) and H-01b trigger (2+ healthy replicas + LB + health-gated
deploys actually available). CI has today only `ci.yml` and `ml.yml`; no
deploy job.

**Trigger (all conditions, after the dependencies):**

- **Two or more healthy replicas behind a load balancer** — the H-01b
  trigger has fired and the H-01b manifests are in use (Kubernetes or
  equivalent). One replica = no rolling deploy to automate.
- **Health-gated deploys available** — `GET /health` (chat) and
  `GET /api/health` (backend) already return `{"status":"ok"}` and are
  wired as readiness/liveness probes by the runtime.
- **Shared state landed or degradation accepted in writing** — cache and
  throttler are in-memory per process (`backend/src/shared/cache/cache.service.ts`)
  and rolling restarts break per-process state; Redis (Phase 4) or an
  explicit accepted degradation must exist first.
- **Release overhead** — the same package is deployed manually more than
  once a week, or a rollback happens without an immutable tag to return to.

**Prerequisite before the first CD job:** an immutable version tag per
package (this checklist), registry credentials and runtime env sourced from
GitHub Secrets or the platform — never committed `.env`, never a plain
`JWT_SECRET` (keep the `CURRENT/PREVIOUS/DEADLINE` rotation). CD promotes
only commits that already passed `ci.yml` (lint + tests + build).

**Manual release checklist (meanwhile — `tag → build → smoke`):**

1. **Tag** — no tag convention exists in the repo yet; use `vX.Y.Z`
   (semver, annotated tag, note in the message which packages changed):
   `git tag -a vX.Y.Z -m "vX.Y.Z: <packages>" && git push origin vX.Y.Z`.
2. **Build from a clean checkout of the tag, per changed package** — never
   build artifacts from the dirty worktree:
   `git worktree add ../release-vX.Y.Z vX.Y.Z` and run each command below
   from inside `../release-vX.Y.Z` (`git worktree remove ../release-vX.Y.Z`
   afterwards).
   - backend: `cd backend && pnpm install --frozen-lockfile && pnpm exec eslint "{src,apps,libs,test}/**/*.ts" && pnpm exec jest --runInBand src/tests --testPathIgnorePatterns scheduling.bench && pnpm build`,
     then `pnpm start:prod` (`pnpm build` is mandatory: migration reads
     `dist/migration/sql/001_create_schema.sql`). The eslint command has no
     `--fix` and jest is scoped exactly as in `ci.yml`; `pnpm lint` mutates
     files and the scaffold `*.spec.ts` are pre-existing failures.
   - frontend: `cd frontend && pnpm install --frozen-lockfile && pnpm lint`,
     then set `VITE_BACKEND_URL=<https api url>` and
     `VITE_CHAT_SERVICE_URL=<wss chat url>` (`export ...` in bash,
     `$env:...` in PowerShell) and run `pnpm build`; serve `dist/`. Vite
     inlines `VITE_*` at build time, so set the deployment URLs before
     building.
   - admin: `cd admin && pnpm install --frozen-lockfile`, then set
     `VITE_BACKEND_URL=<https api url>` and run `pnpm build`; serve `dist/`
     (no lint/test scripts; admin consumes only `VITE_BACKEND_URL`).
   - chat: `cd chat && go mod download && go vet ./... && go test ./internal/bot/... ./internal/auth/... ./internal/config/... ./internal/socket/... ./internal/llm/... ./internal/rag/... -count=1 && go build -o bin/chat-service ./cmd/server`.
   - ml (offline, only if ML code changed): `cd ml && pip install -r requirements.lock.txt && python -m unittest discover -s tests -v`;
     nothing to deploy.
3. **Smoke** — remote hosts over TLS only (`https://`, `wss://`); plain
   `http://`/`ws://` only for localhost:
   - `curl -fsS https://<host>/api/health` and
     `https://<chat-host>/health` → `{"status":"ok"}`.
   - Swagger renders at `https://<host>/api/docs`.
   - Patient login `POST /api/auth/login` (`token`) and admin login
     `POST /api/admin/login` (`atoken`) return `201` (Nest POST default)
     with the token in the response body.
   - One WS handshake to `wss://<chat-host>/ws/chat` with the patient
     `token` header opens.
   - `POST /api/appointments/stripe-webhook` keeps `rawBody: true`
     (signature test passes).
   - **Booking check — isolated environment only** (staging/pilot DB with a
     dedicated test account, a test doctor and free future slots; never
     live patient appointments). Single-booking check: one
     `POST /api/appointments/book-appointment` returns `201` with
     `{"success":true}`; clean up by cancelling it
     (`PATCH /api/appointments/cancel-appointment`) or wiping the test DB.
     Optional load check from the repo root against that same isolated env:
     `k6 run --env BASE_URL=https://<host> --env TOKEN=<test patient jwt> --env DOC_ID=<test docId> scripts/k6/booking-smoke.js`
     (50 VUs colliding on purpose, threshold p95 < 800 ms; its `no 5xx`
     check proves the server holds under collision, not per-request success).
4. **Rollback** — redeploy each package's own last known-good deployed
   version, recorded per package in the deploy log (tag + commit/immutable
   artifact per package). The previous repository tag is not automatically
   the right rollback for a package that did not change. Manual, no CD.

### Cloud IaC activation bar (icebox — H-01c)

Status: **deferred**. Compose is the IaC until further notice (H-01a).
`infra/terraform/` does not exist and must not be created until this trigger
fires. No cloud network, managed database, DNS, secret or service resource
is provisioned before then. No self-managed stateful sets.

**What exists today (H-01a):** versioned `compose.yml` starts `mongo`
(single-node replica set `rs0`), `backend`, `chat`, `frontend`, `admin` and
the optional `observability` profile (Prometheus + Grafana), with
healthchecks and the `mongo_data` named volume. `docs/DOCKER.md` is the run
book. Root `.env` and per-package `.env` files stay local and gitignored;
`.env.example` holds placeholders only.

**Trigger (all conditions):**

- **Named cloud account** — a real provider and account/region are chosen
  and named in this section (provider + account id). No account, no IaC.
- **Managed-Mongo decision recorded** — managed MongoDB replica set via
  `MONGODB_URI` is chosen over self-hosting. No self-managed database
  StatefulSets ever.
- **State backend and secret manager chosen before any resource lands** —
  remote Terraform state (encrypted, versioned, locked) and the secret
  store (env injected at deploy time, never committed) are selected and
  recorded here first.

**Prerequisite before the first `terraform apply`:** state backend and
secret manager selected; `.gitignore` covers Terraform state and tfvars;
gitleaks (H-02, `secrets` job in `ci.yml`) green; no `.env`, `*.tfvars` or
state file committed.

**Scope sketch (only if the trigger fires):**

- **Network** — VPC/VNet with subnets, routing and private access to the
  managed MongoDB.
- **Managed MongoDB** — replica set in the managed service, backups
  enabled, TLS only, reached via `MONGODB_URI`.
- **Two services** — stateless containers for backend (NestJS `:3000`) and
  chat (Go `:4000`), readiness from `GET /api/health` and `GET /health`, env
  from the secret manager, CORS allowlists (`CORS_ORIGINS`,
  `CHAT_ALLOWED_ORIGINS`) and the JWT rotation preserved:
  `JWT_SECRET_CURRENT` (current key; legacy `JWT_SECRET` fallback),
  `JWT_SECRET_PREVIOUS` (accepted only inside the rotation window) and
  `JWT_ROTATION_DEADLINE` (RFC 3339 timestamp). If
  `JWT_ROTATION_DEADLINE` is absent or malformed, both services reject the
  previous secret (fail closed).
- **Out of scope:** self-managed stateful sets (no in-cluster Mongo),
  Redis/queues/outbox worker (Phase 4), CD automation (H-04b), Kubernetes
  manifests (H-01b).

### Vertical Scaling

- Increase server resources (CPU, RAM)
- Database optimization (indexing, query optimization)
- Implement caching (Redis)
- Code optimization (lazy loading, pagination)

### Database Scaling

**MongoDB Replication:**
```
Primary Node (Read/Write)
    ├─ Secondary Node 1 (Read)
    ├─ Secondary Node 2 (Read)
    └─ Arbiter Node (Voting only)
```

**Sharding Strategy:**
```
Collections to shard:
├─ Appointments (by doctorId or date)
├─ Users (by userId)
└─ Doctors (by speciality)

Non-sharding:
└─ Specialities (small collection)
```

## High Availability

### Redundancy

```
Application Redundancy:
├─ Multiple backend instances
├─ Load balancing (active-active)
└─ Auto-failover capability

Database Redundancy:
├─ Replica sets (3+ nodes)
├─ Primary/Secondary architecture
├─ Automatic failover
└─ Backup snapshots

Cache Redundancy:
├─ Redis Sentinel
├─ Master/Slave replication
└─ Automatic failover
```

### Disaster Recovery

```
RTO (Recovery Time Objective): < 15 minutes
RPO (Recovery Point Objective): < 5 minutes

Backup Strategy:
├─ Daily full backups
├─ Hourly incremental backups
├─ Backup retention: 30 days
├─ Backup location: Off-site (S3)
└─ Test: Weekly restore tests
```

### Monitoring and Alerting

```
Metrics to Monitor:
├─ API Response Time (target: < 200ms)
├─ Database Query Time (target: < 100ms)
├─ Error Rate (target: < 0.1%)
├─ CPUUsage (alert: > 80%)
├─ Memory Usage (alert: > 85%)
├─ Disk Space (alert: > 80%)
└─ WebSocket Connections (track trends)

Alert Channels:
├─ Email (critical)
├─ Slack (high)
├─ PagerDuty (critical)
└─ SMS (critical + on-call)
```

### Request Logging (no ELK yet)

- `RequestIdMiddleware` assigns `req.requestId` (`crypto.randomUUID()`, honors incoming `x-request-id`) and returns `X-Request-Id` on every response. Registered in `AppModule.configure()` for `*`.
- `LoggingInterceptor` (global `APP_INTERCEPTOR`) writes one JSON line per request: `{"method","path","status","ms","requestId"}`. Errors also log with their status via `catchError`.
- `HttpRequestIdFilter` (global `APP_FILTER`) propagates the id to client-visible errors: body `{statusCode, message, requestId}` + `X-Request-Id` header. HTTP 429 keeps `Retry-After` via the patched `ThrottlerExceptionFilter` with the same `requestId`.
- CORS exposes `X-Request-Id` (`exposedHeaders`) so the admin panel can read it via axios and display it in toasts.
- Health: backend `GET /api/health` (alias `GET /health`), chat `GET /health`. Both public and exempt from throttling/rate limits so probes never consume quota.
- Metrics: backend `GET /metrics` (`backend/src/shared/metrics/`), chat `GET /metrics` (`chat/internal/socket/metrics.go`, `chat/internal/middleware/metrics.go`). Public by design (Prometheus is not a browser); compose binds backend/prometheus/grafana to `127.0.0.1`.
- Local stack: `docker compose --profile observability up -d` starts Prometheus (`127.0.0.1:9090`, `prometheus.yml` + `alerts.yml`) and Grafana (`127.0.0.1:3001`, `grafana/dashboard.json`, 4 panels). Alert `ChatInboundBackpressure`: `chat_hub_inbound_len > 200` for 1m (verified with `promtool test rules alerts_test.yml`).

## Security Architecture

### Authentication and Authorization

```
User Authentication:
1. Credentials → Hash → Compare (bcrypt)
2. Successful → Issue JWT token
3. Token contains: {userId, role, exp}
4. Subsequent requests include token

Authorization:
├─ Routes protected by Guards
├─ @UseGuards(AuthUserGuard)
├─ @UseGuards(AuthAdminGuard)
└─ @UseGuards(AuthDoctorGuard)
```

### Data Security

```
In Transit:
├─ HTTPS/TLS encryption
├─ WSS (WebSocket Secure)
└─ Strong cipher suites

At Rest:
├─ Database encryption
├─ Environment variables encrypted
├─ Secrets management (Vault)
└─ API keys secured
```

### API Security

```
Rate Limiting (implemented):
├─ Backend (NestJS Throttler, in-memory):
│   ├─ Global default: 100 req/min per IP
│   ├─ Login/Register: 5 req/min per IP
│   ├─ Password reset: 3 req/min per IP
│   └─ Suggest-slot: 30 req/min per user (JWT sub)
├─ Chat (golang.org/x/time/rate, in-memory):
│   ├─ WS handshake: 10 req/min per IP (before upgrade)
│   └─ /pending: 60 req/min per admin
└─ Upgrade path: Redis-backed storage for multi-replica deployments

CORS Configuration (browser origins only):
├─ Frontend: http://localhost:5173
├─ Admin: http://localhost:5174
└─ Production: specify exact domains

Chat Service Endpoints (not part of the CORS allowlist):
├─ WS (patient): ws://localhost:4000/ws/chat
├─ WS (admin): ws://localhost:4000/ws/admin/:conversationId
└─ REST: http://localhost:4000/api/chat/*

Input Validation:
├─ DTO validation
├─ Email format validation
├─ Phone number validation
├─ XSS prevention
└─ SQL injection prevention
```

## Performance Considerations

### Caching Strategy

```
Frontend Cache:
├─ Browser cache (assets, static content)
├─ Service Worker cache
└─ Application cache (Context API state)

Backend Cache (Future):
├─ Redis for frequently accessed data
├─ Cache doctor lists (invalidate on update)
├─ Cache specialities (rarely changes)
└─ Cache user profile (10-minute TTL)

CDN Cache:
├─ Static assets (images, JS, CSS)
├─ Medical documents
└─ Doctor profile pictures (Cloudinary)
```

### Query Optimization

```
Database Indexes:
├─ Users: { email: 1 }, { createdAt: -1 }
├─ Doctors: { speciality: 1 }, { fees: 1 }
├─ Appointments: { userId: 1 }, { doctorId: 1 }
└─ Composite: { doctorId: 1, slotDate: 1 }

Query Patterns:
├─ Use projection to select only needed fields
├─ Pagination for large result sets
├─ Lazy load related data
└─ Aggregate queries on reporting
```

### MonthlyStats Cap and Chat History Pagination

- `MonthlyStats.uniquePatientIds` is capped at **5000 inline IDs** (`MAX_INLINE_PATIENT_IDS`). Overflow goes to the `monthly_stats_patients` Mongo collection (`MonthlyStatsPatient`: `{docId, year, month, patientId}`, unique) and the PG table of the same name.
- `uniquePatients` = inline + spill, kept exact via conditional `$inc` (`$ne` filter / `E11000` catch); the full array is never loaded for counting.
- `migrateMonthlyStats` is idempotent (header upsert + `UNNEST` batches of 1000 + `ON CONFLICT DO NOTHING`). PG `001` creates the table, `003_monthly_stats_spill.sql` hardens it (`IF NOT EXISTS`).
- `GET /api/chat/history/:id` without query params returns the full conversation (legacy). With `?limit=&before=`: `limit` 1–100 (default 50, else 400), `before` ISO-8601 or epoch ms (else 400). Deterministic order: `messages.createdAt` desc + `messages._id` desc; response carries `{messages, pagination:{limit, before, nextBefore, hasMore, total}}`.
- Upgrade path (no sharding): past ~10k messages per conversation, move to a separate `chat_messages` collection keyed by `{conversationId, createdAt}`; the `before/limit` contract stays unchanged.

### Frontend Optimization

```
Code Splitting:
├─ Route-based code splitting (React.lazy)
├─ Component-level lazy loading
├─ Dynamic imports for utilities
└─ Separate bundles for admin/patient

Asset Optimization:
├─ Image optimization (WebP format)
├─ Minification and compression
├─ Tree shaking for unused code
└─ Gzip compression for responses
```

## ADR-01: Hybrid SOA stays

Status: Accepted
Date: 2026-10-14
Author: Sebastian906

### Context

Hybrid SOA healthy: modular NestJS monolith (`backend/src/app.module.ts`)
plus standalone Go chat (`chat/cmd/server/main.go`, `GET /ws/chat`,
`GET /ws/admin/:conversationId`, `GET /api/chat/pending`,
`GET /api/chat/history/:conversationId`, `PATCH /api/chat/close/:conversationId`).
No ADR records the decision; split pressure (microservices) has no written bar.

### Decision

Keep the current style. No microservice split without scale evidence.
Apply ports-and-adapters ONLY in new modules (Availability / Waitlist /
Notification) via `AvailabilityRepository` and `Notifier` ports
(`backend/src/shared/ports/`). No rewrite of the monolith, no retrofit
of old modules (auth, users, doctors, appointments, scheduling,
specialities, reports, admin, migration).

### Split triggers (all measurable, any one opens the discussion)

- Team > 8 devs with sustained merge/deploy contention on one repo.
- Deploy coupling pain: one module forces rollback of unrelated modules
  repeatedly (tracked in release notes).
- Chat CPU needs independent scaling from the NestJS process (sustained
  p95 latency breach on WS with backend idle, per `/metrics`).
- Single-process load saturation (event-loop lag / GC pauses) not fixed
  by vertical scaling or indexing/caching.
- Stable, well-defined domain boundaries proven by the ports above.

### Consequences

Positive: low operational cost, simple local dev (`pnpm` per package,
fixed ports 3000/5173/5174/4000), evolvable behind ports.
Negative: deploy is atomic (no independent deploys), noisy-neighbor risk
between modules, future extraction needs adapter work.

### Alternatives considered

- Full microservices now: rejected, no scale signal, multiplies ops cost.
- Hexagonal retrofit of old modules: rejected, high churn for zero user value.
- Standalone ADR file (`docs/ADR-01-hybrid-soa.md`): rejected in favor of
  this embedded record to avoid committed-doc sprawl; extract to
  `docs/adr/` only when 3+ ADRs exist.

### Ports

- `AvailabilityRepository`: `claimSlot` / `releaseSlot` / `getBookedSlots`
  (`session?: unknown`; Mongoose adapter casts to `ClientSession`).
- `Notifier`: `notify({to, subject, html, text?})`; SMTP adapter reuses
  the `password-reset.service.ts` nodemailer pattern via `ConfigService`.
- Tests mock the ports (see `backend/src/tests/ports.spec.ts`);
  no direct Mongoose import in domain/services of new modules.

## Future Extensibility

### Potential Enhancements

1. **Event-Driven Architecture**
   - Migrate to message queues (RabbitMQ, Kafka)
   - Decouple services further
   - Enable real-time notifications

2. **Additional Services**
   ```
   Payment Service (separate)
   ├─ Handles Stripe integration
   └─ Manages transactions independently

   Notification Service
   ├─ Email notifications
   ├─ SMS notifications (Twilio)
   ├─ Push notifications
   └─ In-app notifications

   Analytics Service
   ├─ User behavior tracking
   ├─ Performance metrics
   └─ Business intelligence
   ```

3. **GraphQL API Layer**
   - GraphQL endpoint alongside REST
   - Apollo Server integration
   - Query optimization

4. **Machine Learning Integration**
   - Doctor recommendation engine
   - Demand prediction
   - Appointment no-show prediction

5. **Blockchain (Optional)**
   - Medical record verification
   - Appointment verification
   - Payment verification

### Migration Roadmap

```
Phase 1 (Current): Monolith + Microservices
├─ Single backend + Chat microservice
└─ Direct service calls

Phase 2 (6 months): Event-Driven
├─ Message queue implementation
├─ Asynchronous processing
└─ Event sourcing for critical operations

Phase 3 (12 months): Microservices Migration
├─ Split Auth Service
├─ Split Payments Service
├─ Split Notifications Service
└─ Service mesh integration (optional)

Phase 4 (18 months+): Advanced Features
├─ AI/ML integration
├─ Advanced analytics
├─ Mobile app services
└─ IoT integration (wearables)
```

---

**Document Version**: 1.0.0  
**Last Updated**: September 2026  
**Architecture Maturity**: Production-Ready  
**SOA Compliance**: High
