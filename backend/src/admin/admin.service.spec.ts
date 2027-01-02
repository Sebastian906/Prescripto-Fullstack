import { Test, TestingModule } from '@nestjs/testing';
import { model } from 'mongoose';
import { AdminService } from './admin.service';
import { DoctorSchema } from 'src/doctors/schemas/doctor.schema';

describe('AdminService', () => {
  let service: AdminService;

  beforeEach(async () => {
    const module: TestingModule = await Test.createTestingModule({
      providers: [AdminService],
    })
      .useMocker(() => ({}))
      .compile();

    service = module.get<AdminService>(AdminService);
  });

  it('should be defined', () => {
    expect(service).toBeDefined();
  });
});

describe('AdminService.addDoctor', () => {
  const body = {
    name: 'Dr House',
    email: 'house@test.com',
    password: 'Password123!',
    speciality: 'Cardiology',
    degree: 'MD',
    experience: '10',
    about: 'Diagnostician',
    fees: '100',
    address: JSON.stringify({ line1: 'A', line2: 'B' }),
  };

  function build() {
    const save = jest.fn().mockResolvedValue(undefined);
    const doctorModel = jest
      .fn()
      .mockImplementation((doc: object) => ({ ...doc, save }));
    const specialityModel = {
      findOne: jest
        .fn()
        .mockResolvedValue({ name: 'Cardiology', active: true }),
    };
    const doctorService = { invalidateDoctorsList: jest.fn() };
    const uploadImage = jest
      .fn()
      .mockResolvedValue({ secure_url: 'https://cdn.example/img.png' });
    const adminService = new AdminService(
      doctorModel as never,
      {} as never,
      {} as never,
      specialityModel as never,
      doctorService as never,
      { uploadImage } as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
    );
    return { adminService, doctorModel, save, uploadImage, doctorService };
  }

  it('crea doctor sin archivo de imagen y no llama a Cloudinary', async () => {
    const { adminService, doctorModel, save, uploadImage, doctorService } =
      build();

    await expect(adminService.addDoctor(body, undefined)).resolves.toEqual({
      success: true,
      message: 'Doctor added successfully',
    });

    expect(uploadImage).not.toHaveBeenCalled();
    expect(doctorModel).toHaveBeenCalledWith(
      expect.objectContaining({ image: '', email: body.email }),
    );
    expect(save).toHaveBeenCalledTimes(1);
    expect(doctorService.invalidateDoctorsList).toHaveBeenCalledTimes(1);
  });

  it('sube la imagen cuando hay archivo y guarda secure_url', async () => {
    const { adminService, doctorModel, uploadImage } = build();

    await adminService.addDoctor(body, {} as Express.Multer.File);

    expect(uploadImage).toHaveBeenCalledTimes(1);
    expect(doctorModel).toHaveBeenCalledWith(
      expect.objectContaining({ image: 'https://cdn.example/img.png' }),
    );
  });
});

describe('Doctor schema', () => {
  it('acepta image vacía por defecto (alta sin archivo)', async () => {
    const DoctorModel = model('DoctorNoImageTest', DoctorSchema);
    const doc = new DoctorModel({
      name: 'Dr X',
      email: 'x@test.com',
      password: 'hash',
      speciality: 'Cardiology',
      degree: 'MD',
      experience: '10',
      about: 'bio',
      fees: 100,
      address: { line1: 'A', line2: 'B' },
    });

    await expect(doc.validate()).resolves.toBeUndefined();
    expect(doc.image).toBe('');
  });
});
