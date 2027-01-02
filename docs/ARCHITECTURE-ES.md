# Diseño de Arquitectura - Prescripto

## Tabla de Contenidos

- [Resumen Ejecutivo](#resumen-ejecutivo)
- [Descripción General de La Arquitectura](#descripción-general-de-la-arquitectura)
- [Arquitectura Orientada a Servicios (SOA)](#arquitectura-orientada-a-servicios-soa)
- [Identificación de Servicios](#identificación-de-servicios)
- [Patrones de Comunicación](#patrones-de-comunicación)
- [Flujo de Datos de Arquitectura](#flujo-de-datos-de-arquitectura)
- [Dependencias de Servicios](#dependencias-de-servicios)
- [Selecciones Tecnológicas](#selecciones-tecnológicas)
- [Estrategia de Escalabilidad](#estrategia-de-escalabilidad)
- [Alta Disponibilidad](#alta-disponibilidad)
- [Arquitectura de Seguridad](#arquitectura-de-seguridad)
- [Consideraciones de Desempeño](#consideraciones-de-desempeño)
- [ADR-01: SOA híbrida se mantiene](#adr-01-soa-híbrida-se-mantiene)
- [Extensibilidad Futura](#extensibilidad-futura)

## Resumen Ejecutivo

Prescripto implementa una **arquitectura híbrida orientada a servicios (SOA)** que combina un backend monolítico modular con microservicios independientes. Este enfoque proporciona los beneficios de ambos sistemas monolíticos (simplicidad, facilidad de desarrollo) y microservicios (escalabilidad, independencia) mientras mantiene límites de servicio claros.

La arquitectura está diseñada para:
- Soportar escalado independiente de diferentes funcionalidades empresariales
- Permitir despliegue separado de servicios no acoplados
- Proporcionar contratos claros entre servicios vía APIs
- Facilitar colaboración de equipos y propiedad de servicios
- Asegurar consistencia de datos en todo el sistema
- Mantener compatibilidad hacia atrás

## Descripción General de la Arquitectura

### Arquitectura del Sistema de Alto Nivel

```
┌─────────────────────────────────────────────────────────────────┐
│                     CAPA DE CLIENTE                             │
├───────────────────┬──────────────────┬──────────────────────────┤
│   Frontend React  │   Admin Vue      │     Chat Widget          │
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
    ┌────▼─────┐   ┌─────────▼────────┐   ┌─────▼────┐   ┌────────▼───────┐
    │ Servicio │   │ Servicio de      │   │ Servicio │   │ Servicio de    │
    │ Auth     │   │ Perfil de Usuario│   │  Doctor  │   │ Cita           │
    └────┬─────┘   └────────┬─────────┘   └─────┬────┘   └────────┬───────┘
         │                  │                   │                 │
    ┌────▼────────────────────────────────────────────────────────▼───┐
    │         Capa de Infraestructura Compartida                      │
    │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐           │
    │  │   Base de    │  │  Cloudinary  │  │    Stripe    │           │
    │  │   Datos      │  │   (CDN)      │  │   (Pagos)    │           │
    │  │  (MongoDB)   │  └──────────────┘  └──────────────┘           │
    │  └──────────────┘  ┌──────────────┐  ┌──────────────┐           │
    │  ┌──────────────┐  │    Redis*    │  │   Logging    │           │
    │  │  Nodemailer  │  │   (Cache)    │  │  (Servicio)  │           │
    │  │   (Email)    │  └──────────────┘  └──────────────┘           │
    │  └──────────────┘                                               │
    └─────────────────────────────────────────────────────────────────┘
         │
         └─────────────────────────────────────────────────────────┐
                                                                   │
                        ┌──────────────────────┐                   │
                        │ Microservicio Chat   │                   │
                        │  (Go + Echo)         │                   │
                        │  - Servidor WebSocket│                   │
                        │  - Almacenamiento    │                   │
                        │  - Lógica Bot        │                   │
                        └──────────────────────┘                   │
                                     │                             │
                        ┌────────────▼───────────┐                 │
                        │  MongoDB (BD Chat)     ├─────────────────┘
                        └────────────────────────┘
```

![Diagrama de Arquitectura de Software](./images/architecture-diagram.svg)

### Capas Arquitectónicas

1. **Capa de Cliente**
   - SPA React (Interfaz de Paciente)
   - SPA Vue (Panel de Administración)
   - Widget de Chat (Comunicación en Tiempo Real)

2. **Capa de API Gateway**
   - API REST NestJS
   - Enrutamiento de solicitudes y autenticación
   - Agregación y transformación de respuestas

3. **Capa de Servicio**
   - Servicios modulares (Usuarios, Doctores, Citas, etc.)
   - Encapsulación de lógica de negocio
   - Comunicación entre servicios

4. **Capa de Acceso a Datos**
   - MongoDB (almacén de datos principal)
   - PostgreSQL (migración y análisis)
   - Servicios de terceros (Stripe, Cloudinary)

5. **Capa de Microservicio**
   - Servicio de Chat (Go)
   - Servidor WebSocket independiente
   - Mensajería asíncrona

![Diagrama de Clases UML](./images/uml-class-diagram.svg)

## Arquitectura Orientada a Servicios (SOA)

### Principios de SOA Aplicados

#### 1. **Contratos de Servicio**
Cada servicio expone interfaces bien definidas (APIs REST):

```
Contrato del Servicio de Usuarios:
├── POST /api/users/register
├── POST /api/users/login
├── GET /api/users/:id
├── PUT /api/users/:id
└── DELETE /api/users/:id

Contrato del Servicio de Doctores:
├── GET /api/doctors
├── GET /api/doctors/:id
├── POST /api/doctors (admin)
├── PUT /api/doctors/:id (admin)
└── DELETE /api/doctors/:id (admin)

Contrato del Servicio de Citas:
├── POST /api/appointments
├── GET /api/appointments/user/:userId
├── GET /api/appointments/doctor/:doctorId
├── PUT /api/appointments/:id/cancel
└── PUT /api/appointments/:id/complete
```

#### 2. **Bajo Acoplamiento**
Los servicios interactúan a través de APIs bien definidas, no accediendo directamente a datos del otro:

```typescript
// Malo: Acceso directo a BD (Alto acoplamiento)
const user = User.findById(userId);
const doctorDirect = Doctor.findById(doctorId);

// Bueno: Llamada a API de servicio (Bajo acoplamiento)
const doctorData = await doctorsService.getDoctorById(doctorId);
const userData = await usersService.getUserProfile(userId);
```

#### 3. **Alta Cohesión**
La funcionalidad relacionada está agrupada dentro de servicios:

```
Servicio de Usuarios (Alta Cohesión)
├── Registro de usuario
├── Autenticación de usuario
├── Gestión de perfil de usuario
└── Validación de datos de usuario

Servicio de Citas (Alta Cohesión)
├── Reserva de cita
├── Programación de cita
├── Seguimiento de estado de cita
└── Gestión de espacios
```

#### 4. **Servicios Sin Estado**
Cada solicitud de servicio contiene todo el contexto necesario:

```typescript
// Sin estado: Todo el contexto en la solicitud
@Post('appointments')
bookAppointment(
  @Body() dto: CreateAppointmentDto,
  @Req() req: Request
) {
  const userId = req.user.id; // Del token JWT
  // El servicio no mantiene estado de sesión
}
```

#### 5. **Registro de Servicio**
Todos los servicios son descubribles a través del sistema de módulos de NestJS:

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

### Beneficios de SOA en Prescripto

| Beneficio | Implementación |
|---------|----------------|
| **Desarrollo Independiente** | Los equipos trabajar en servicios diferentes simultáneamente |
| **Escalabilidad** | Servicios críticos (Citas) escalan independientemente |
| **Flexibilidad Tecnológica** | Servicio de chat en Go (stack tecnológico diferente) |
| **Reutilización** | Servicios exponen APIs usables por múltiples clientes |
| **Mantenibilidad** | Límites claros de servicio reducen complejidad |
| **Aislamiento de Fallos** | Fallos de servicio no se propagan a todo el sistema |

## Identificación de Servicios

### Servicios de Dominio de Negocio

#### 1. **Servicio de Autenticación**
**Responsabilidad**: Verificación de identidad de usuario y gestión de tokens

```
Operaciones:
├── Registro de usuario
├── Validación de correo/contraseña
├── Integración OAuth
├── Generación de token JWT
├── Restablecimiento de contraseña
└── Validación de token

Dependencias:
├── Servicio de Usuarios (datos del usuario)
├── Servicio de Email (restablecimiento)
└── Proveedores OAuth externos (Google, Facebook, Microsoft, Twitter/X)

Contrato de API:
├── POST /auth/register
├── POST /auth/login
├── GET  /auth/{google|facebook|microsoft|twitter}
├── GET  /auth/{google|facebook|microsoft|twitter}/callback
├── POST /auth/request-password-reset
├── POST /auth/reset-password
└── POST /auth/direct-reset-password
```

#### 2. **Servicio de Usuarios**
**Responsabilidad**: Gestión de usuarios pacientes/clientes

```
Operaciones:
├── CRUD de perfil de usuario
├── Gestión de información personal
├── Gestión de dirección
├── Carga de foto de perfil
└── Validación de datos de usuario

Dependencias:
├── Servicio de Cloudinary (almacenamiento)
├── Servicio de Autenticación (permisos)
└── Base de datos (colección User)

Contrato de API:
├── GET /api/users/:id
├── PUT /api/users/:id
├── GET /api/users (admin)
├── DELETE /api/users/:id (admin)
└── POST /api/users/:id/upload-photo
```

![Diagrama de Casos de Uso de Pacientes](./images/patient-case.svg)

#### 3. **Servicio de Doctores**
**Responsabilidad**: Gestión de profesionales de la salud

```
Operaciones:
├── Registro de doctor
├── Gestión de perfil de doctor
├── Asignación de especialidad
├── Gestión de disponibilidad
├── Reserva/liberación de espacios
├── Autenticación de doctor

Dependencias:
├── Servicio de Especialidades
├── Servicio de Programación
├── Servicio de Cloudinary
├── Servicio de Autenticación
└── Base de datos (colección Doctor)

Contrato de API:
├── GET /api/doctors (listar)
├── GET /api/doctors/:id
├── GET /api/doctors/speciality/:speciality
├── POST /api/doctors (admin)
├── PUT /api/doctors/:id (admin)
├── DELETE /api/doctors/:id (admin)
├── PATCH /api/doctors/change-availability/:id
├── GET /api/doctors/appointments (para doctor)
├── PATCH /api/doctors/complete-appointment
└── PATCH /api/doctors/cancel-appointment
```

#### 4. **Servicio de Citas**
**Responsabilidad**: Reserva y gestión de citas principales

![Diagrama de Flujo de Citas](./images/appointment-flow.svg)

```
Operaciones:
├── Creación de cita
├── Programación de cita
├── Cancelación de cita
├── Finalización de cita
├── Seguimiento de estado
├── Procesamiento de pago

Dependencias:
├── Servicio de Usuarios (datos)
├── Servicio de Doctores (disponibilidad)
├── Servicio de Programación (validación)
├── Servicio de Stripe (pago)
├── Servicio de Reportes (métricas)
└── Base de datos (colección Appointment)

Contrato de API:
├── POST /api/appointments (crear)
├── GET /api/appointments/user/:userId
├── GET /api/appointments/doctor/:doctorId
├── PUT /api/appointments/:id/cancel
├── PUT /api/appointments/:id/complete
└── GET /api/appointments/:id (detalles)
```

#### 5. **Servicio de Especialidades**
**Responsabilidad**: Gestión de especialidades médicas

```
Operaciones:
├── CRUD de especialidad
├── Asociaciones doctor-especialidad
├── Filtrado por especialidad

Dependencias:
├── Servicio de Doctores
└── Base de datos (colección Specialities)

Contrato de API:
├── GET /api/specialities
├── POST /api/specialities (admin)
├── PUT /api/specialities/:id (admin)
└── DELETE /api/specialities/:id (admin)
```

#### 6. **Servicio de Programación**
**Responsabilidad**: Gestión de espacios de cita

```
Operaciones:
├── Generación de espacios
├── Validación de espacios
├── Reserva de espacios
├── Liberación/cancelación
├── Cálculo de disponibilidad

Dependencias:
├── Servicio de Doctores
├── Base de datos (datos de espacios)
└── Cache (opcional, desempeño)

Contrato de API:
├── GET /api/scheduling/slots/:doctorId/:date
├── POST /api/scheduling/book-slot
├── DELETE /api/scheduling/release-slot/:slotId
└── GET /api/scheduling/availability/:doctorId
```

#### 7. **Servicio de Administración**
**Responsabilidad**: Administración del sistema y análítica

```
Operaciones:
├── Agregación de métricas del sistema
├── Estadísticas de citas
├── Seguimiento de ingresos
├── Análisis de usuarios
├── Análisis de desempeño de doctor
├── Configuración del sistema

Dependencias:
├── Servicio de Usuarios
├── Servicio de Doctores
├── Servicio de Citas
├── Servicio de Reportes
└── Base de datos (todas las colecciones)

Contrato de API:
├── GET /api/admin/analytics
├── GET /api/admin/appointments/stats
├── GET /api/admin/users/stats
├── GET /api/admin/revenue
├── GET /api/admin/doctors/performance
└── GET /api/admin/specialities
```

### Almacén de características (Feature Store) (en espera, no implementado)

Estado: solo diseño. Sin código, sin recopilación, sin programador de tareas (scheduler).

Activador (se exigen todas las condiciones, antes de iniciar cualquier trabajo):
- archivo `ml/registry/metrics.json` firmado con `holdout.logistic.auc >= 0.70`
- número real de `appointments` (citas) > 100 mil (`isSynthetic: { $ne: true }`)

Se exigen ambas; ninguna sustituye a la otra. La duración de la ejecución nocturna
de `pnpm ml:predict` se registra como observación, no como activador.

Estructura (en caso de activarse): `$match`/`$project` de MongoDB + `$group` por paciente →
un documento de características por cita, cada noche → puntuación por lotes (batch scoring) mediante el artefacto `score.ts` existente. El pipeline alimenta al generador de características en TypeScript; no reimplementa `deriveLabel` (`ml-serving/features/feature-engineering.ts`).

Descartado: Spark/MapReduce. El pipeline de agregación proporciona el paralelismo necesario para este volumen; utilizar un clúster para una tarea que tarda unos pocos segundos supone una sobrecarga innecesaria. No se reconsiderará a menos que surjan pruebas que lo justifiquen (más de 10 millones de filas o la necesidad de realizar uniones/joins verdaderamente distribuidos).

Recordatorio: los conjuntos de datos externos en `ml/data/` no se tienen en cuenta para el activador.

#### 8. **Servicio de Reportes**
**Responsabilidad**: Generación de reportes y exportación de datos

```
Operaciones:
├── Reportes de citas
├── Reportes de ingresos
├── Reportes de desempeño
├── Reportes de actividad
├── Exportar a PDF
├── Exportar a Excel

Dependencias:
├── Servicio de Citas
├── Servicio de Doctores
├── Servicio de Usuarios
├── Librería jsPDF
├── Librería XLSX
└── Base de datos

Contrato de API:
├── POST /api/reports/appointments-report
├── POST /api/reports/revenue-report
├── POST /api/reports/doctor-performance
├── POST /api/reports/export-pdf
└── POST /api/reports/export-excel
```

#### 9. **Microservicio de Chat** (Servicio Independiente)
**Responsabilidad**: Mensajería en tiempo real y soporte

```
Operaciones:
├── Gestión de conexiones WebSocket
├── Enrutamiento de mensajes
├── Modo asistente (IA)
├── Modo soporte (contacto admin)
├── Persistencia de mensajes
├── Gestión de sesión

Dependencias:
├── MongoDB (almacenamiento)
├── JWT (autenticación)
└── Externo (servicio IA opcional)

Contrato de API:
├── WebSocket /ws/connect
├── Eventos de mensaje (enviar, recibir)
├── Gestión de sala
└── Autenticación de usuario
```

![Diagrama de Casos de Uso del Chatbot](./images/chatbot-case.svg)

#### 9.1 Clasificación de intents (A-04)

- Las reglas keyword siguen siendo el fallback en `chat/internal/bot/engine.go` (`classify`).
- Ruta opcional embedding-first (`CHAT_INTENT_EMBED_ENABLED`, default `false`): los comandos exactos y los handoffs explícitos a `contact_admin` siguen siendo deterministas; la PII se redacta con `rag.Redact` antes de un `POST /embeddings` OpenAI-compatible por mensaje no exacto, coseno contra prototipos por intent construidos desde anclas sintéticas (`intent_embed_assets/anchors.json`), umbral `CHAT_INTENT_EMBED_THRESHOLD` (default `0.695`). Bajo umbral cae al path keyword.
- Ledger de cap mensual en `intent_embed_usage` (Mongo), kill switch `CHAT_INTENT_KILL_SWITCH`, rollback = flag `false`.
- No se usa contenido real de usuarios como training data; nunca se loguea `content`.
- Detalles: `docs/CHAT-INTENT-ES.md`.

### Servicios de Infraestructura

#### 10. **Servicio de Cloudinary**
- Carga de imágenes y almacenamiento
- Distribución CDN
- Optimización de imágenes

#### 11. **Servicio de Stripe**
- Procesamiento de pagos
- Gestión de transacciones
- Facturación

![Diagrama de Secuencia de Pagos](./images/payment-sequence.svg)

#### 12. **Servicio de Email (Nodemailer)**
- Correos de restablecimiento
- Confirmaciones de cita
- Notificaciones del sistema

#### 13. **Servicio de Guardia de Autenticación**
- Validación de JWT
- Protección de rutas
- Control de acceso basado en roles

## Patrones de Comunicación

### Comunicación Síncrona (HTTP/REST)

**Caso de uso**: Interacciones directas de solicitud-respuesta

```
Componente A (Frontend)
    │
    │ HTTP GET /api/doctors
    ▼
Controlador NestJS
    │
    │ Enruta a Servicio
    ▼
Servicio de Doctores
    │
    │ Consulta Base de Datos
    ▼
MongoDB (Colección Doctores)
    │
    │ Retorna datos
    ▼
Servicio de Doctores
    │
    │ Formatea respuesta
    ▼
Controlador NestJS
    │
    │ HTTP 200 + Datos
    ▼
Componente A (Frontend)
```

**Flujo de Ejemplo: Reservar Cita**

```
1. Frontend envía POST /api/appointments
   └─ Body: { userId, doctorId, date, time }

2. Controlador de Citas recibe solicitud
   └─ Valida DTO

3. Servicio de Citas procesa:
   ├─ Llama Servicio de Programación para validar espacio
   ├─ Llama Servicio de Doctores para detalles
   ├─ Llama Servicio de Usuarios para detalles
   ├─ Procesa pago con Stripe
   └─ Crea cita en Base de Datos

4. Retorna confirmación a Frontend
   └─ Estado: 201 Created + datos de cita
```

### Comunicación Asíncrona (WebSocket)

**Caso de uso**: Mensajería y notificaciones en tiempo real

```
Usuario (Widget Chat Frontend)
    │
    │ Conectar WebSocket (ws://localhost:4000)
    ▼
Microservicio Chat (Go)
    ├─ Autentica usuario
    ├─ Crea conexión
    └─ Escucha mensajes
         │
         │ Usuario envía mensaje
         ▼
    Manejador de Mensaje
         ├─ Valida mensaje
         ├─ Enruta (Asistente o Soporte)
         ├─ Almacena en MongoDB
         └─ Envía respuesta
              │
              │ Mensaje WebSocket
              ▼
Usuario (Frontend)
```

**Diagramas de Secuencia Detallados:**

![Diagrama de Secuencia de Citas](./images/appointment-sequence.svg)

![Diagrama de Secuencia de Autenticación](./images/auth-sequence.svg)

![Diagrama de Secuencia de Chat](./images/chat-sequence.svg)

### Arquitectura Impulsada por Eventos (Futuro)

**Actual**: HTTP síncrono
**Futuro**: Podría incorporar:
- Eventos de confirmación de cita
- Eventos de estado de pago
- Cambios de disponibilidad
- Notificaciones de email

```
Evento Cita Creada
    │
    ├─ Disparador: Servicio de Email (enviar confirmación)
    ├─ Disparador: Servicio de Reportes (actualizar métricas)
    ├─ Disparador: Servicio de Notificaciones (notificar usuario)
    └─ Disparador: Servicio de Chat (confirmación)
```

## Flujo de Datos de Arquitectura

### Flujo Detallado de Reserva de Cita

```
Paso 1: Usuario selecciona doctor y hora
        ↓
Paso 2: Frontend envía POST /api/appointments
        ├─ URL: /api/appointments
        ├─ Método: POST
        ├─ Encabezado: Authorization: Bearer <token>
        └─ Body: {
             userId: "user123",
             doctorId: "doc456",
             slotDate: "2026-04-15",
             slotTime: "10:00"
           }
        ↓
Paso 3: Controlador de Citas valida solicitud
        ├─ Valida DTO
        ├─ Valida token JWT
        └─ Extrae userId del token
        ↓
Paso 4: Servicio de Citas procesa reserva
        ├─ Valida disponibilidad de espacio
        │  └─ Llama Servicio de Programación
        │     └─ Verifica slots_booked de Doctor
        │
        ├─ Recupera datos del usuario
        │  └─ Llama Servicio de Usuarios
        │     └─ Obtiene documento User
        │
        ├─ Recupera datos del doctor
        │  └─ Llama Servicio de Doctores
        │     └─ Obtiene documento Doctor
        │
        ├─ Procesa pago
        │  └─ Llama Stripe API
        │     └─ Carga tarjeta (monto: doctor.fees)
        │
        ├─ Crea cita
        │  └─ Guarda en colección Appointments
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
        ├─ Actualiza espacios de doctor
        │  └─ Agrega espacio de tiempo a Doctor.slots_booked
        │
        └─ Envía correo de confirmación
           └─ Llama Servicio de Email
              └─ Envía vía Nodemailer
        ↓
Paso 5: Retorna respuesta a Frontend
        └─ Estado: 201 Created
           {
             success: true,
             data: appointment,
             message: "Cita reservada exitosamente"
           }
        ↓
Paso 6: Frontend muestra confirmación
        ├─ Muestra detalles de cita
        ├─ Muestra número de referencia
        └─ Redirige a Mis Citas
```

### Flujo de Búsqueda y Filtro

```
Usuario busca "cardiólogos menores a $100"
    ↓
Frontend: GET /api/doctors?speciality=Cardiology&maxFees=100
    ↓
Controlador de Doctores enruta a Servicio
    ↓
Servicio de Doctores:
├─ Consulta MongoDB: { speciality: "Cardiology", fees: { $lte: 100 } }
│  ├─ Filtra por especialidad
│  ├─ Filtra por honorarios
│  └─ Aplica ordenamiento/paginación
│
└─ Transforma documentos:
   ├─ Elimina datos sensibles (contraseñas)
   ├─ Agrega estado de disponibilidad
   └─ Formatea respuesta
    ↓
Retorna a Frontend: Array de doctores coincidentes
    ↓
Frontend renderiza tarjetas de doctor con:
├─ Nombre, especialidad, calificaciones
├─ Honorarios y calificaciones
├─ Estado de disponibilidad
└─ Botón "Reservar Ahora"
```

## Dependencias de Servicios

### Grafo de Dependencias

```
Frontend (React)
    ├─ Depende de: API NestJS
    └─ Endpoints necesarios:
       ├─ /auth/* (autenticación)
       ├─ /api/doctors/* (búsqueda)
       ├─ /api/appointments/* (reserva)
       ├─ /api/users/* (perfil)
       └─ /api/specialities/* (opciones filtro)

Panel Admin (Vue)
    ├─ Depende de: API NestJS
    └─ Endpoints necesarios:
       ├─ /auth/* (autenticación)
       ├─ /api/admin/* (dashboards)
       ├─ /api/users/* (gestión)
       ├─ /api/doctors/* (gestión)
       ├─ /api/appointments/* (supervisión)
       └─ /api/reports/* (generación)

Widget Chat (WebSocket)
    ├─ Depende de: Microservicio Chat
    └─ Necesita:
       ├─ Conexión WebSocket
       ├─ Autenticación
       └─ Enrutamiento de mensaje

Backend NestJS
    ├─ Servicio de Autenticación
    │  ├─ Depende de: Servicio de Usuarios
    │  ├─ Depende de: Proveedores OAuth
    │  └─ Actualiza: colección User
    │
    ├─ Servicio de Usuarios
    │  ├─ Depende de: Servicio de Cloudinary
    │  └─ Actualiza: colección User
    │
    ├─ Servicio de Doctores
    │  ├─ Depende de: Servicio de Especialidades
    │  ├─ Depende de: Servicio de Programación
    │  ├─ Depende de: Servicio de Cloudinary
    │  └─ Actualiza: colección Doctor
    │
    ├─ Servicio de Citas
    │  ├─ Depende de: Servicio de Usuarios
    │  ├─ Depende de: Servicio de Doctores
    │  ├─ Depende de: Servicio de Programación
    │  ├─ Depende de: Servicio de Stripe
    │  ├─ Depende de: Servicio de Reportes
    │  └─ Actualiza: colección Appointment
    │
    ├─ Servicio de Programación
    │  ├─ Depende de: Servicio de Doctores
    │  └─ Lee: colección Doctor
    │
    ├─ Servicio de Administración
    │  ├─ Depende de: Todos los servicios
    │  └─ Lee: Todas las colecciones
    │
    ├─ Servicio de Reportes
    │  ├─ Depende de: Servicio de Citas
    │  ├─ Depende de: Servicio de Doctores
    │  └─ Lee: Todas las colecciones
    │
    └─ Infraestructura Compartida:
       ├─ Servicio de Base de Datos (MongoDB)
       ├─ Servicio de Cloudinary
       ├─ Servicio de Stripe
       ├─ Servicio de Email
       └─ Servicio de Cache (opcional)

Microservicio Chat (Go)
    ├─ Depende de: MongoDB
    ├─ Depende de: JWT (Autenticación)
    └─ Independiente de: Backend NestJS
```

### Matriz de Interacción de Servicios

| Servicio A | Llama | Servicio B | Propósito |
|------------|-------|-----------|---------|
| Citas | → | Usuarios | Obtener datos de usuario |
| Citas | → | Doctores | Obtener disponibilidad |
| Citas | → | Programación | Validar disponibilidad |
| Citas | → | Stripe | Procesar pago |
| Citas | → | Email | Enviar confirmación |
| Doctores | → | Especialidades | Validar especialidad |
| Doctores | → | Programación | Gestionar espacios |
| Administración | → | Todos los servicios | Agregar métricas |
| Reportes | → | Citas | Generar reportes |
| Reportes | → | Doctores | Datos de desempeño |
| Reportes | → | Usuarios | Análítica de usuarios |
| Chat | ⟷ | Ninguno | Microservicio independiente |

## Selecciones Tecnológicas

### ¿Por qué NestJS para Backend?

```
Requisitos:
✓ Framework Node.js escalable
✓ Soporte para TypeScript
✓ Arquitectura modular incorporada
✓ Inyección de dependencias
✓ Configuración basada en decoradores
✓ Validación incorporada
✓ Integración Swagger/OpenAPI
✓ Comunidad fuerte

NestJS proporciona:
├─ @Module() para encapsulación
├─ @Controller() para endpoints
├─ @Injectable() para servicios
├─ Guardias para autenticación
├─ Interceptores para aspectos
├─ Middleware
└─ Filtros de excepción
```

### ¿Por qué Go para Servicio de Chat?

```
Requisitos:
✓ Soporte para alta concurrencia
✓ Manejo de WebSocket en tiempo real
✓ Bajo consumo de memoria
✓ Compilación rápida
✓ Ideal para microservicio

Go proporciona:
├─ Goroutines (concurrencia ligera)
├─ Framework Echo (mínimo, rápido)
├─ Soporte WebSocket incorporado
├─ Compilación a binario estático
├─ Fácil despliegue
└─ Excelente para cargas I/O
```

### ¿Por qué MongoDB?

```
Requisitos:
✓ Datos semi-estructurados (esquema flexible)
✓ Escalabilidad horizontal
✓ Consultas de agregación en tiempo real
✓ Buena para datos de citas/espacios

MongoDB proporciona:
├─ Almacenamiento basado en documentos
├─ Evolución de esquema flexible
├─ Framework de agregación incorporado
├─ Replicación y sharding
├─ Excelentes herramientas
└─ Mongoose ODM para Node.js
```

### ¿Por qué React + Vue?

```
React (Frontend):
├─ Basado en componentes
├─ Context API para estado
├─ Ecosistema grande
├─ Excelente para interfaz
└─ SEO-friendly

Vue (Admin):
├─ Curva de aprendizaje facilidad
├─ Composition API
├─ Tamaño de bundle menores
├─ Excelente para herramientas
└─ Desempeño óptimo
```

## Estrategia de Escalabilidad

### Escalado Horizontal

**Replicación de Servicio Backend:**

```
                    ┌─ Balanceador ─┐
                    │ (nginx/HA)    │
                    └────────┬──────┘
                             │
        ┌────────────────────┼────────────────────┐
        │                    │                    │
    ┌───▼──────┐         ┌───▼──────┐         ┌───▼──────┐
    │ Backend  │         │ Backend  │         │ Backend  │
    │Instancia1│         │Instancia2│         │Instancia3│
    │ :3001    │         │ :3002    │         │ :3003    │
    └──┬───────┘         └─┬────────┘         └─┬────────┘
       │                   │                    │
       └───────────────────┼────────────────────┘
                           │
                 ┌─────────▼────────────┐
                 │  Conjunto de Réplica │
                 │   MongoDB/Cluster    │
                 └──────────────────────┘
```

**Despliegue Frontend/Admin:**

```
CDN Tradicional:
┌───────────────────────────────┐
│ CloudFront / Cloudflare       │
│ ├─ Ubicaciones globales       │
│ └─ Cacha de recursos estáticos│
└──────────────────┬────────────┘
                   │
        ┌──────────┼──────────┐
        │          │          │
    ┌───▼──┐    ┌──▼──┐    ┌──▼──┐
    │ UE   │    │USA  │    │ASIA │
    │Edge  │    │Edge │    │Edge │
    └──────┘    └─────┘    └─────┘
```

**Escalado de Microservicio de Chat:**

```
Múltiples Instancias:
                    ┌───────────────┐
                    │Balanceador    │
                    │(para WS)      │
                    └───────┬───────┘
                            │
        ┌───────────────────┼───────────────────┐
        │                   │                   │
    ┌───▼────┐           ┌──▼──┐            ┌───▼──┐
    │ Chat   │           │Chat │            │Chat  │
    │Server1 │           │S2   │            │ S3   │
    │ :8001  │           │:8002│            │:8003 │
    └────────┘           └─────┘            └──────┘
        │                   │                   │
        └───────────────────┼───────────────────┘
                            │
                  ┌─────────▼────────┐
                  │Cola de Mensaje   │
                  │(RabbitMQ/Redis)  │
                  └──────────────────┘
```

### Barra de activación de Kubernetes (icebox — H-01b)

Estado: **icebox, sin manifiestos**. `k8s/` no existe y no debe crearse
hasta que se dispare este gatillo. No se escribe YAML de
Deployment/Service/Ingress, Helm ni Kustomize antes de eso.

**Depende de:** H-01a (servicio de réplica única estable, sin deuda abierta
de correctitud/incidentes) y H-04a (las métricas existen y pueden probar la
necesidad). H-04a está satisfecho: Prometheus (`127.0.0.1:9090`) y Grafana
(`127.0.0.1:3001`) corren bajo el perfil de compose `observability`,
scrapeando `:3000/metrics` del backend y `:4000/metrics` del chat cada 15s.
El gatillo sigue sin poder dispararse hasta que H-01a esté estable.

**Gatillo (cualquiera, solo tras cumplir ambas dependencias):**

- **Segunda réplica del backend** — p95 de latencia HTTP por encima de
  `200 ms` (objetivo de monitoreo de este doc) durante 7 días consecutivos
  con carga normal, tras intentar escalado vertical, índices y caché. Medir
  con
  `histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket{job="backend"}[5m])))`
  desde `GET /metrics` del backend (`@prometheus-io/client`:
  `http_requests_total`, `http_request_duration_seconds`,
  `suggest_latency_seconds`, `mongo_errors_total`). Tratar el umbral como
  propuesta y recalibrarlo contra el dashboard de H-04a: su panel de p95
  solo cubre `suggest_latency_seconds`, así que para el p95 de todas las
  requests del backend usa la query filtrada de arriba.
- **Escalado independiente del chat** — según ADR-01: brecha sostenida de
  p95 de latencia WS con el backend ocioso, o `chat_hub_inbound_len`
  sostenido sobre `150` durante 2 minutos (banda warn; la regla existente
  `ChatInboundBackpressure` en `alerts.yml` dispara sobre `200` durante 1m —
  los drops empiezan en `BackpressureThreshold = 200` en
  `chat/internal/socket/metrics.go`).
- **Drops por backpressure** — cualquier incremento de
  `chat_hub_inbound_dropped_total{reason="backpressure"}`, incluso si
  `chat_hub_inbound_len` se estanca en `200`; la regla
  `ChatInboundBackpressure` también dispara por tasa de drops.
- **Split de equipo o aislamiento multi-tenant** — necesidad documentada de
  desplegar/poseer servicios de forma independiente.

**Prerrequisito antes de una segunda réplica del backend:** la caché
(`backend/src/shared/cache/cache.service.ts`) y el storage del throttler
son en memoria por proceso. Dos réplicas del backend sin store compartido
(Redis, Fase 4) implican cachés y rate limits por instancia; o se acepta
esa degradación explícitamente o se implementa antes el store compartido.

**Esbozo de alcance (solo si el gatillo se dispara):**

- **Deployment** — contenedores stateless de backend (NestJS) y chat (Go),
  env desde ConfigMap/Secret, readiness desde `GET /health` (chat) y
  `GET /api/health` (backend), sin volúmenes persistentes.
- **Service** — ClusterIP interno por workload; el chat es un
  Deployment/Service separado que escala independiente del backend.
- **Ingress** — terminación TLS; preserva el prefijo `/api`, Swagger en
  `/api/docs`, rutas WS (`/ws/chat`, `/ws/admin/:conversationId`),
  `X-Request-Id`/`Retry-After`, allowlists CORS (`CORS_ORIGINS`,
  `CHAT_ALLOWED_ORIGINS`) y `rawBody: true` para Stripe.
- **MongoDB** — Mongo Atlas gestionado (replica set) vía `MONGODB_URI`.
  Sin Mongo stateful auto-hospedado in-cluster, sin StatefulSets de bases
  de datos.
- **Frontend/Admin** — builds estáticos `dist/` servidos desde
  CDN/object storage, fuera del clúster.

**Fuera de alcance hasta Fase 4:** Redis, colas, worker de outbox
(`docs/NOTIFICATIONS-ES.md`, "pre-worker") y push en tiempo real. H-01b
no añade YAML en `k8s/*`. CI no tiene job de deploy hoy.

### Barra de activación de CD (icebox — H-04b)

Estado: **icebox, sin pipeline**. `.github/workflows/cd.yml` no existe y
no debe crearse hasta que se dispare este gatillo. No se escribe workflow de
deploy, push a registry ni automatización de release antes de eso. Los
deploys manuales versionados por paquete siguen siendo la única vía.

**Depende de:** H-01a (servicio de réplica única estable, sin deuda abierta
de correctitud/incidentes), H-04a (las métricas y el dashboard existen para
probar la necesidad — satisfecho) y el gatillo de H-01b (2+ réplicas
healthy + LB + deploys con health-gate disponibles de verdad). CI tiene hoy
solo `ci.yml` y `ml.yml`; ningún job de deploy.

**Gatillo (todas las condiciones, tras las dependencias):**

- **Dos o más réplicas healthy detrás de un balanceador** — el gatillo de
  H-01b ya se disparó y sus manifiestos están en uso (Kubernetes o
  equivalente). Una réplica = no hay rolling deploy que automatizar.
- **Deploys con health-gate disponibles** — `GET /health` (chat) y
  `GET /api/health` (backend) ya responden `{"status":"ok"}` y están
  cableados como probes de readiness/liveness por el runtime.
- **Estado compartido listo o degradación aceptada por escrito** — la caché
  y el throttler son en memoria por proceso
  (`backend/src/shared/cache/cache.service.ts`) y los rolling restarts rompen
  el estado por proceso; Redis (Fase 4) o una degradación aceptada
  explícitamente deben existir antes.
- **Coste de release** — el mismo paquete se despliega manualmente más de
  una vez por semana, o un rollback ocurre sin un tag inmutable al que volver.

**Prerrequisito antes del primer job de CD:** un tag versionado inmutable
por paquete (este checklist), credenciales de registry y env de runtime
desde GitHub Secrets o la plataforma — nunca un `.env` commiteado, nunca
un `JWT_SECRET` plano (mantener la rotación `CURRENT/PREVIOUS/DEADLINE`).
CD promueve solo commits que ya pasaron `ci.yml` (lint + tests + build).

**Checklist manual de release (mientras tanto — `tag → build → smoke`):**

1. **Tag** — el repo aún no tiene convención de tags; usar `vX.Y.Z`
   (semver, tag anotado, indicando en el mensaje qué paquetes cambiaron):
   `git tag -a vX.Y.Z -m "vX.Y.Z: <paquetes>" && git push origin vX.Y.Z`.
2. **Build desde un checkout limpio del tag, por paquete cambiado** — nunca
   construir artefactos desde el worktree sucio:
   `git worktree add ../release-vX.Y.Z vX.Y.Z` y ejecutar cada comando
   dentro de `../release-vX.Y.Z` (quitar con
   `git worktree remove ../release-vX.Y.Z` al terminar).
   - backend: `cd backend && pnpm install --frozen-lockfile && pnpm exec eslint "{src,apps,libs,test}/**/*.ts" && pnpm exec jest --runInBand src/tests --testPathIgnorePatterns scheduling.bench && pnpm build`,
     y luego `pnpm start:prod` (`pnpm build` es obligatorio: la migración lee
     `dist/migration/sql/001_create_schema.sql`). El eslint va sin `--fix` y
     jest queda limitado igual que en `ci.yml`; `pnpm lint` muta archivos y
     los `*.spec.ts` scaffold son fallos preexistentes.
   - frontend: `cd frontend && pnpm install --frozen-lockfile && pnpm lint`,
     luego definir `VITE_BACKEND_URL=<https api url>` y
     `VITE_CHAT_SERVICE_URL=<wss chat url>` (`export ...` en bash,
     `$env:...` en PowerShell) y ejecutar `pnpm build`; servir `dist/`. Vite
     incrusta `VITE_*` en el build, así que las URLs de despliegue se
     definen antes de construir.
   - admin: `cd admin && pnpm install --frozen-lockfile`, luego definir
     `VITE_BACKEND_URL=<https api url>` y ejecutar `pnpm build`; servir
     `dist/` (sin scripts de lint/test; admin solo consume
     `VITE_BACKEND_URL`).
   - chat: `cd chat && go mod download && go vet ./... && go test ./internal/bot/... ./internal/auth/... ./internal/config/... ./internal/socket/... ./internal/llm/... ./internal/rag/... -count=1 && go build -o bin/chat-service ./cmd/server`.
   - ml (offline, solo si cambió código ML): `cd ml && pip install -r requirements.lock.txt && python -m unittest discover -s tests -v`;
     nada que desplegar.
3. **Smoke** — hosts remotos solo con TLS (`https://`, `wss://`);
   `http://`/`ws://` únicamente para localhost:
   - `curl -fsS https://<host>/api/health` y
     `https://<chat-host>/health` → `{"status":"ok"}`.
   - Swagger renderiza en `https://<host>/api/docs`.
   - Login paciente `POST /api/auth/login` (`token`) y login admin
     `POST /api/admin/login` (`atoken`) devuelven `201` (default POST de
     Nest) con el token en el cuerpo.
   - Un handshake WS a `wss://<chat-host>/ws/chat` con el header `token`
     del paciente abre.
   - `POST /api/appointments/stripe-webhook` conserva `rawBody: true`
     (el test de firma pasa).
   - **Chequeo de booking — solo en entorno aislado** (BD de
     staging/piloto con cuenta de prueba dedicada, doctor de prueba y slots
     futuros libres; nunca sobre citas reales de pacientes). Chequeo de una
     sola reserva: `POST /api/appointments/book-appointment` devuelve `201`
     con `{"success":true}`; limpiar cancelando
     (`PATCH /api/appointments/cancel-appointment`) o limpiando la BD de
     prueba. Chequeo de carga opcional desde la raíz del repo contra ese
     mismo entorno aislado:
     `k6 run --env BASE_URL=https://<host> --env TOKEN=<test patient jwt> --env DOC_ID=<test docId> scripts/k6/booking-smoke.js`
     (50 VUs colisionando a propósito, umbral p95 < 800 ms; su check
     `no 5xx` prueba que el servidor aguanta la colisión, no el éxito por
     request).
4. **Rollback** — redeploy de la última versión desplegada conocida-buena de
   cada paquete, registrada por paquete en el log de deploy (tag + commit/
   artefacto inmutable por paquete). El tag anterior del repo no es
   automáticamente el rollback correcto para un paquete que no cambió.
   Manual, sin CD.

### Barra de activación de IaC cloud (icebox — H-01c)

Estado: **deferred**. compose es la IaC hasta nuevo aviso (H-01a).
`infra/terraform/` no existe y no debe crearse hasta que se dispare este
gatillo. Ningún recurso cloud de red, base de datos gestionada, DNS,
secreto o servicio se aprovisiona antes de eso. Sin stateful sets
autogestionados.

**Lo que existe hoy (H-01a):** `compose.yml` versionado levanta `mongo`
(replica set de un nodo `rs0`), `backend`, `chat`, `frontend`, `admin` y el
perfil opcional `observability` (Prometheus + Grafana), con healthchecks y el
volumen nombrado `mongo_data`. `docs/DOCKER.md` es el runbook. El `.env`
raíz y los `.env` por paquete quedan locales y en `.gitignore`; los
`.env.example` solo tienen placeholders.

**Gatillo (todas las condiciones):**

- **Cuenta cloud nombrada** — existe proveedor y cuenta/región reales y se
  escriben en esta sección (proveedor + account id). Sin cuenta, sin IaC.
- **Decisión de Mongo gestionado registrada** — se elige MongoDB gestionado
  (replica set vía `MONGODB_URI`) frente a autohospedado. Nunca StatefulSets
  de base de datos autogestionados.
- **State backend y gestor de secretos elegidos antes de que aterrice
  cualquier recurso** — state remoto de Terraform (cifrado, versionado, con
  lock) y almacén de secretos (env inyectado en deploy, nunca commiteado) se
  eligen y registran aquí primero.

**Prerrequisito antes del primer `terraform apply`:** state backend y gestor
de secretos elegidos; `.gitignore` cubre state y tfvars de Terraform;
gitleaks (H-02, job `secrets` en `ci.yml`) en verde; ningún `.env`,
`*.tfvars` ni archivo de state commiteado.

**Esbozo de alcance (solo si el gatillo se dispara):**

- **Red** — VPC/VNet con subredes, ruteo y acceso privado al MongoDB
  gestionado.
- **MongoDB gestionado** — replica set en el servicio gestionado, con
  backups, solo TLS, accedido vía `MONGODB_URI`.
- **Dos servicios** — contenedores stateless para backend (NestJS `:3000`) y
  chat (Go `:4000`), readiness desde `GET /api/health` y `GET /health`, env
  desde el gestor de secretos, allowlists CORS (`CORS_ORIGINS`,
  `CHAT_ALLOWED_ORIGINS`) y la rotación JWT preservada:
  `JWT_SECRET_CURRENT` (clave actual; fallback legacy `JWT_SECRET`),
  `JWT_SECRET_PREVIOUS` (aceptada solo dentro de la ventana de rotación) y
  `JWT_ROTATION_DEADLINE` (timestamp RFC 3339). Si `JWT_ROTATION_DEADLINE`
  falta o es inválido, ambos servicios rechazan el secreto anterior
  (fail closed).
- **Fuera de alcance:** stateful sets autogestionados (sin Mongo
  in-cluster), Redis/colas/worker de outbox (Fase 4), automatización CD
  (H-04b), manifiestos de Kubernetes (H-01b).

### Escalado Vertical

- Aumentar recursos de servidor (CPU, RAM)
- Optimización de base de datos (indexación, optimización)
- Implementar caché (Redis)
- Optimización de código

### Escalado de Base de Datos

**Replicación de MongoDB:**
```
Nodo Principal (Lectura/Escritura)
    ├─ Nodo Secundario 1 (Lectura)
    ├─ Nodo Secundario 2 (Lectura)
    └─ Nodo Árbitro (Solo votación)
```

**Estrategia de Sharding:**
```
Colecciones a fragmentar:
├─ Citas (por doctorId o fecha)
├─ Usuarios (por userId)
└─ Doctores (por especialidad)

Sin fragmentar:
└─ Especialidades (colección pequeña)
```

## Alta Disponibilidad

### Redundancia

```
Redundancia de Aplicación:
├─ Múltiples instancias backend
├─ Balanceo de carga (activo-activo)
└─ Capacidad de failover automático

Redundancia de BD:
├─ Conjuntos de réplica (3+ nodos)
├─ Arquitectura Primario/Secundario
├─ Failover automático
└─ Snapshots de backup

Redundancia de Caché:
├─ Sentinel de Redis
├─ Replicación Maestro/Esclavo
└─ Failover automático
```

### Recuperación ante Desastres

```
RTO (Objetivo de Tiempo de Recuperación): < 15 minutos
RPO (Objetivo de Punto de Recuperación): < 5 minutos

Estrategia de Backup:
├─ Backups completos diarios
├─ Backups incrementales cada hora
├─ Retención: 30 días
├─ Ubicación: Off-site (S3)
└─ Prueba: Restauración semanal
```

### Monitoreo y Alertas

```
Métricas a Monitorear:
├─ Tiempo de Respuesta API (objetivo: < 200ms)
├─ Tiempo de Consulta BD (objetivo: < 100ms)
├─ Tasa de Error (objetivo: < 0.1%)
├─ Uso CPU (alerta: > 80%)
├─ Uso Memoria (alerta: > 85%)
├─ Espacio Disco (alerta: > 80%)
└─ Conexiones WebSocket (seguimiento)

Canales de Alerta:
├─ Email (crítica)
├─ Slack (alta)
├─ PagerDuty (crítica)
└─ SMS (crítica + on-call)
```

### Registro de solicitudes (sin ELK)

- `RequestIdMiddleware` asigna `req.requestId` (`crypto.randomUUID()`, respeta `x-request-id` entrante) y devuelve `X-Request-Id` en cada respuesta. Se registra en `AppModule.configure()` para `*`.
- `LoggingInterceptor` (global `APP_INTERCEPTOR`) escribe una línea JSON por request: `{"method","path","status","ms","requestId"}`. Los errores también se registran con su estado vía `catchError`.
- `HttpRequestIdFilter` (global `APP_FILTER`) propaga el id a los errores visibles: cuerpo `{statusCode, message, requestId}` + cabecera `X-Request-Id`. El 429 mantiene `Retry-After` vía `ThrottlerExceptionFilter` parcheado con el mismo `requestId`.
- CORS expone `X-Request-Id` (`exposedHeaders`) para que el panel admin lo lea con axios y lo muestre en los toasts.

## Arquitectura de Seguridad

### Autenticación y Autorización

```
Autenticación de Usuario:
1. Credenciales → Hash → Comparar (bcrypt)
2. Exitosa → Emitir token JWT
3. Token contiene: {userId, role, exp}
4. Solicitudes posteriores incluyen token

Autorización:
├─ Rutas protegidas por Guardias
├─ @UseGuards(AuthUserGuard)
├─ @UseGuards(AuthAdminGuard)
└─ @UseGuards(AuthDoctorGuard)
```

### Seguridad de Datos

```
En Tránsito:
├─ Encriptación HTTPS/TLS
├─ WSS (WebSocket Seguro)
└─ Suite de cifras fuerte

En Reposo:
├─ Encriptación de base de datos
├─ Variables de entorno encriptadas
├─ Gestión de secretos (Vault)
└─ Claves de API seguras
```

### Seguridad de API

```
Limitación de Velocidad (implementado):
├─ Backend (NestJS Throttler, in-memory):
│   ├─ Global por defecto: 100 req/min por IP
│   ├─ Login/Registro: 5 req/min por IP
│   ├─ Restablecimiento contraseña: 3 req/min por IP
│   └─ Suggest-slot: 30 req/min por usuario (JWT sub)
├─ Chat (golang.org/x/time/rate, in-memory):
│   ├─ Handshake WS: 10 req/min por IP (antes del upgrade)
│   └─ /pending: 60 req/min por admin
└─ Ruta de upgrade: almacenamiento Redis para despliegues multi-replica

Configuración CORS (solo orígenes del navegador):
├─ Frontend: http://localhost:5173
├─ Admin: http://localhost:5174
├─ Chat: ws://localhost:4000
└─ Producción: dominios exactos

Enpoints del servicio de Chat (no es parte de la lista de acceso de CORS):
├─ WS (paciente): ws://localhost:4000/ws/chat
├─ WS (admin): ws://localhost:4000/ws/admin/:conversationId
└─ REST: http://localhost:4000/api/chat/*

Validación de Entrada:
├─ Validación DTO
├─ Validación formato email
├─ Validación número teléfono
├─ Prevención XSS
└─ Prevención inyección SQL
```

## Consideraciones de Desempeño

### Estrategia de Caché

```
Caché Frontend:
├─ Caché navegador (recursos, contenido estático)
├─ Caché de Service Worker
└─ Caché de aplicación (estado Context API)

Caché Backend (Futuro):
├─ Redis para datos accedidos frecuentemente
├─ Caché lista de doctores (invalidar en cambio)
├─ Caché especialidades (rara vez cambia)
└─ Caché perfil usuario (TTL 10 minutos)

Caché CDN:
├─ Recursos estáticos (imágenes, JS, CSS)
├─ Documentos médicos
└─ Fotos de perfil de doctores
```

### Optimización de Consultas

```
Índices de Base de Datos:
├─ Usuarios: { email: 1 }, { createdAt: -1 }
├─ Doctores: { speciality: 1 }, { fees: 1 }
├─ Citas: { userId: 1 }, { doctorId: 1 }
└─ Composición: { doctorId: 1, slotDate: 1 }

Patrones de Consulta:
├─ Usar proyección para seleccionar solo campos necesarios
├─ Paginación para conjunto grande
├─ Carga perezosa de datos relacionados
└─ Agregación en reportes
```

### Tope de MonthlyStats y paginación del historial del chat

- `MonthlyStats.uniquePatientIds` se capa en **5000 IDs inline** (`MAX_INLINE_PATIENT_IDS`). El excedente va a la colección Mongo `monthly_stats_patients` (`MonthlyStatsPatient`: `{docId, year, month, patientId}`, único) y a la tabla PG del mismo nombre.
- `uniquePatients` = inline + spill, exacto vía `$inc` condicional (filtro `$ne` / catch `E11000`); nunca se carga el array completo para contar.
- `migrateMonthlyStats` es idempotente (upsert de cabecera + batches `UNNEST` de 1000 + `ON CONFLICT DO NOTHING`). `001` crea la tabla en PG, `003_monthly_stats_spill.sql` la endurece (`IF NOT EXISTS`).
- `GET /api/chat/history/:id` sin query params devuelve la conversación completa (legacy). Con `?limit=&before=`: `limit` 1–100 (defecto 50, si no 400), `before` ISO-8601 o epoch ms (si no 400). Orden determinístico: `messages.createdAt` desc + `messages._id` desc; la respuesta incluye `{messages, pagination:{limit, before, nextBefore, hasMore, total}}`.
- Ruta de mejora (sin sharding): superados ~10k mensajes por conversación, migrar a colección separada `chat_messages` con clave `{conversationId, createdAt}`; el contrato `before/limit` no cambia.

### Optimización Frontend

```
División de Código:
├─ División basada en ruta (React.lazy)
├─ Carga perezosa a nivel componente
├─ Importaciones dinámicas para utilidades
└─ Bundles separados para admin/paciente

Optimización de Recursos:
├─ Optimización de imagen (formato WebP)
├─ Minificación y compresión
├─ Tree shaking para código no usado
└─ Compresión Gzip para respuestas
```

## ADR-01: SOA híbrida se mantiene

Estado: Aceptado
Fecha: 2026-10-14
Autor: Sebastian906

### Contexto

SOA híbrida sana: monolito modular NestJS (`backend/src/app.module.ts`)
más chat Go standalone (`chat/cmd/server/main.go`, `GET /ws/chat`,
`GET /ws/admin/:conversationId`, `GET /api/chat/pending`,
`GET /api/chat/history/:conversationId`, `PATCH /api/chat/close/:conversationId`).
Sin ADR que registre la decisión; la presión de partir a microservicios no tiene barra escrita.

### Decisión

Se mantiene el estilo actual. Sin partir a microservicios sin evidencia de escala.
Ports-and-adapters SOLO en módulos nuevos (Availability / Waitlist /
Notification) vía ports `AvailabilityRepository` y `Notifier`
(`backend/src/shared/ports/`). Sin reescribir el monolito, sin retrofit
de módulos viejos (auth, users, doctors, appointments, scheduling,
specialities, reports, admin, migration).

### Disparadores de split (medibles, cualquiera abre la discusión)

- Equipo > 8 devs con contención sostenida de merges/deploys en un repo.
- Dolor de acoplamiento de deploy: un módulo fuerza rollback de módulos
  no relacionados de forma repetida (visible en notas de release).
- El chat necesita escalar CPU independiente del proceso NestJS (brecha
  sostenida del umbral p95 de latencia WS con backend ocioso, según `/metrics`).
- Saturación del proceso único (event-loop lag / pausas GC) no resuelta
  con escalado vertical ni índices/caché.
- Límites de dominio estables y bien definidos, probados por los ports.

### Consecuencias

Positivas: coste operativo bajo, dev local simple (`pnpm` por paquete,
puertos fijos 3000/5173/5174/4000), evolutivo tras los ports.
Negativas: el deploy es atómico (sin deploys independientes), riesgo de
vecino ruidoso entre módulos, futura extracción exigirá trabajo de adapters.

### Alternativas consideradas

- Microservicios ahora: rechazado, sin señal de escala, multiplica coste ops.
- Retrofit hexagonal de módulos viejos: rechazado, alto churn sin valor de usuario.
- Archivo ADR separado (`docs/ADR-01-hybrid-soa.md`): rechazado a favor de
  este registro embebido para evitar proliferación de `.md` comprometidos;
  extraer a `docs/adr/` solo cuando haya 3+ ADRs.

### Ports

- `AvailabilityRepository`: `claimSlot` / `releaseSlot` / `getBookedSlots`
  (`session?: unknown`; el adapter Mongoose castea a `ClientSession`).
- `Notifier`: `notify({to, subject, html, text?})`; el adapter SMTP reutiliza
  el patrón nodemailer de `password-reset.service.ts` vía `ConfigService`.
- Los tests mockean los ports (ver `backend/src/tests/ports.spec.ts`);
  sin import directo de Mongoose en dominio/servicios nuevos.

## Extensibilidad Futura

### Mejoras Potenciales

1. **Arquitectura Impulsada por Eventos**
   - Migrar a colas de mensajes (RabbitMQ, Kafka)
   - Desacoplamiento adicional de servicios
   - Notificaciones en tiempo real

2. **Servicios Adicionales**
   ```
   Servicio de Pago (separado)
   ├─ Integración de Stripe
   └─ Gestión de transacciones independiente

   Servicio de Notificación
   ├─ Notificaciones por email
   ├─ Notificaciones SMS (Twilio)
   ├─ Notificaciones push
   └─ Notificaciones en app

   Servicio de Análisis
   ├─ Seguimiento de comportamiento
   ├─ Métricas de desempeño
   └─ Inteligencia de negocio
   ```

3. **Capa GraphQL**
   - Endpoint GraphQL junto con REST
   - Integración Apollo Server
   - Optimización de consultas

4. **Integración de Machine Learning**
   - Engine de recomendación de doctor
   - Predicción de demanda
   - Predicción de no-presentación

5. **Blockchain (Opcional)**
   - Verificación de registro médico
   - Verificación de cita
   - Verificación de pago

### Hoja de Ruta de Migración

```
Fase 1 (Actual): Monolito + Microservicios
├─ Backend único + Microservicio de chat
└─ Llamadas directas de servicio

Fase 2 (6 meses): Arquitectura Impulsada por Eventos
├─ Implementación de cola de mensajes
├─ Procesamiento asíncrono
└─ Event sourcing para operaciones críticas

Fase 3 (12 meses): Migración a Microservicios
├─ Separar Servicio de Autenticación
├─ Separar Servicio de Pagos
├─ Separar Servicio de Notificaciones
└─ Integración de malla de servicios (opcional)

Fase 4 (18+ meses): Características Avanzadas
├─ Integración IA/ML
├─ Análisis avanzado
├─ Servicios de app móvil
└─ Integración IoT (wearables)
```

---

**Versión del Documento**: 1.0.0  
**Última Actualización**: Septiembre 2026  
**Madurez de Arquitectura**: Listo para Producción  
**Cumplimiento de SOA**: Alto
