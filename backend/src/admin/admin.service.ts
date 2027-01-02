import {
  BadRequestException,
  Inject,
  Injectable,
  NotFoundException,
  Optional,
  UnauthorizedException,
} from '@nestjs/common';
import { InjectModel } from '@nestjs/mongoose';
import { isEmail } from 'class-validator';
import { Model } from 'mongoose';
import { Doctor, DoctorDocument } from 'src/doctors/schemas/doctor.schema';
import { CloudinaryService } from 'src/shared/cloudinary/cloudinary.service';
import * as bcrypt from 'bcrypt';
import { LoginAdminDto } from './dto/login-admin.dto';
import { JwtService } from '@nestjs/jwt';
import { ConfigService } from '@nestjs/config';
import { DoctorsService } from 'src/doctors/doctors.service';
import {
  Appointment,
  AppointmentDocument,
} from 'src/appointments/schemas/appointment.schema';
import { User, UserDocument } from 'src/users/schemas/user.schema';
import {
  Speciality,
  SpecialityDocument,
} from 'src/specialities/schemas/speciality.schema';
import {
  Notification,
  NotificationDocument,
} from 'src/notifications/schemas/notification.schema';
import { AuditService } from 'src/audit/audit.service';
import { AvailabilityService } from 'src/availability/availability.service';
import * as outboxPort from 'src/shared/ports/outbox.port';
import { NotificationsFanout } from 'src/notifications/notifications.fanout';

const NOTIFICATIONS_LOG_LIMIT = 200;

@Injectable()
export class AdminService {
  constructor(
    @InjectModel(Doctor.name)
    private readonly doctorModel: Model<DoctorDocument>,
    @InjectModel(Appointment.name)
    private readonly appointmentModel: Model<AppointmentDocument>,
    @InjectModel(User.name) private readonly userModel: Model<UserDocument>,
    @InjectModel(Speciality.name)
    private readonly specialityModel: Model<SpecialityDocument>,
    private readonly doctorService: DoctorsService,
    private readonly cloudinaryService: CloudinaryService,
    private readonly jwtService: JwtService,
    private readonly configService: ConfigService,
    private readonly auditService: AuditService,
    private readonly availabilityService: AvailabilityService,
    // Al final para no desplazar los args posicionales que usa cancel-audit.spec.
    @InjectModel(Notification.name)
    private readonly notificationModel: Model<NotificationDocument>,
    // Opcionales: el spec construye el service con 10 args → quedan undefined.
    @Optional()
    @Inject(outboxPort.OUTBOX)
    private readonly outbox?: outboxPort.Outbox,
    @Optional()
    private readonly notificationsFanout?: NotificationsFanout,
  ) {}

  async addDoctor(
    body: any,
    imageFile?: Parameters<CloudinaryService['uploadImage']>[0],
  ) {
    const {
      name,
      email,
      password,
      speciality,
      degree,
      experience,
      about,
      fees,
      address,
    } = body;

    if (
      !name ||
      !email ||
      !password ||
      !speciality ||
      !degree ||
      !experience ||
      !about ||
      !fees ||
      !address
    ) {
      throw new BadRequestException('Missing details');
    }

    const specialityDoc = await this.specialityModel.findOne({
      name: speciality,
      active: true,
    });

    if (!specialityDoc) {
      throw new BadRequestException(
        `Speciality "${speciality}" does not exist. ` +
          `Please create it first in the Specialities panel.`,
      );
    }

    if (!isEmail(email)) {
      throw new BadRequestException('Please enter a valid email');
    }

    if (password.length < 8) {
      throw new BadRequestException(
        'Please enter a stronger password (min 8 characters)',
      );
    }

    const salt = await bcrypt.genSalt(10);
    const hashedPassword = await bcrypt.hash(password, salt);

    let imageUrl = '';
    if (imageFile) {
      const imageUpload = await this.cloudinaryService.uploadImage(imageFile);
      imageUrl = imageUpload.secure_url;
    }

    let parsedAddress: { line1: string; line2: string };
    try {
      parsedAddress = JSON.parse(address);
    } catch {
      throw new BadRequestException('address must be valid JSON');
    }

    const newDoctor = new this.doctorModel({
      name,
      email,
      image: imageUrl,
      password: hashedPassword,
      speciality,
      degree,
      experience,
      about,
      fees: Number(fees),
      address: parsedAddress,
    });

    await newDoctor.save();
    this.doctorService.invalidateDoctorsList();

    return { success: true, message: 'Doctor added successfully' };
  }

  async getAllDoctors() {
    return this.doctorService.getAllDoctors();
  }

  loginAdmin(body: LoginAdminDto) {
    if (!body) {
      throw new BadRequestException('Request body is missing');
    }

    const { email, password } = body;

    const adminEmail = this.configService.get<string>('ADMIN_EMAIL');
    const adminPassword = this.configService.get<string>('ADMIN_PASSWORD');

    if (email !== adminEmail || password !== adminPassword) {
      throw new UnauthorizedException('Invalid credentials');
    }

    const token = this.jwtService.sign(email + password, {
      secret: this.configService.get<string>('JWT_SECRET'),
    });

    return { success: true, token };
  }

  async getAllAppointments(): Promise<{
    success: boolean;
    appointments: AppointmentDocument[];
  }> {
    const appointments = await this.appointmentModel.find({});
    return { success: true, appointments };
  }

  // Log operativo (solo lectura) de las notificaciones emitidas a todos los
  // usuarios. Sin joins: la fila ya trae IDs + timestamps + copy estatico.
  async getAllNotifications(): Promise<{
    success: boolean;
    notifications: NotificationDocument[];
  }> {
    const notifications = await this.notificationModel
      .find({})
      .sort({ createdAt: -1 })
      .limit(NOTIFICATIONS_LOG_LIMIT)
      .lean()
      .exec();
    return { success: true, notifications };
  }

  async cancelAppointment(
    appointmentId: string,
  ): Promise<{ success: boolean; message: string }> {
    const appointment = await this.appointmentModel.findById(appointmentId);

    if (!appointment) {
      throw new NotFoundException('Appointment not found');
    }

    if (appointment.cancelled) {
      throw new BadRequestException('Appointment is already cancelled');
    }

    const cancelledAt = Date.now();
    await this.appointmentModel.findByIdAndUpdate(appointmentId, {
      cancelled: true,
      cancelledAt,
    });

    // Productor del outbox: sin transaccion → best-effort (session undefined).
    const cancelledPayload: outboxPort.CancelledPayload = {
      appointmentId: String(appointment._id),
      patientId: appointment.userId,
      doctorId: appointment.docId,
      cancelledAt: new Date(cancelledAt),
    };
    try {
      await this.outbox?.append('cancelled', cancelledPayload, undefined);
    } catch (e) {
      console.log('outbox append failed:', e);
    }

    const { docId, slotDate, slotTime } = appointment;
    // slots_booked read-only: solo Availability.
    await this.availabilityService.releaseSlot(docId, slotDate, slotTime);

    // AuthAdminGuard sets no actor id (contract intact) → literal 'admin'.
    try {
      await this.auditService?.record({
        actorId: 'admin',
        role: 'admin',
        action: 'appointment.cancel',
        entityId: appointmentId,
        at: new Date(),
      });
    } catch (e) {
      console.log('audit record failed:', e);
    }

    // Entrega best-effort: nunca rompe el cancel.
    void this.notificationsFanout?.dispatchSafe(
      'cancelled',
      cancelledPayload,
      String(appointment.userData?.email ?? ''),
    );

    return { success: true, message: 'Appointment Cancelled' };
  }

  async getDashboard(): Promise<{
    success: boolean;
    dashData: {
      doctors: number;
      appointments: number;
      patients: number;
      latestAppointments: AppointmentDocument[];
    };
  }> {
    const [doctorCount, userCount, appointments] = await Promise.all([
      this.doctorModel.countDocuments(),
      this.userModel.countDocuments(),
      this.appointmentModel.find({}).sort({ date: -1 }).limit(5).lean(),
    ]);

    const dashData = {
      doctors: doctorCount,
      appointments: await this.appointmentModel.countDocuments(),
      patients: userCount,
      latestAppointments: appointments,
    };

    return { success: true, dashData };
  }
}
