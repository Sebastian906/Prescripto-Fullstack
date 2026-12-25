import {
  BadRequestException,
  Injectable,
  Logger,
  UnauthorizedException,
} from '@nestjs/common';
import { InjectModel } from '@nestjs/mongoose';
import { User, UserDocument } from './schemas/user.schema';
import { Model } from 'mongoose';
import { JwtService } from '@nestjs/jwt';
import { ConfigService } from '@nestjs/config';
import { RegisterUserDto } from './dto/register-user.dto';
import * as bcrypt from 'bcrypt';
import { randomBytes } from 'node:crypto';
import { isEmail } from 'class-validator';
import { LoginUserDto } from './dto/login-user.dto';
import { UpdateProfileUserDto } from './dto/update-profile.dto';
import { CloudinaryService } from 'src/shared/cloudinary/cloudinary.service';

@Injectable()
export class UsersService {
  constructor(
    @InjectModel(User.name) private readonly userModel: Model<UserDocument>,
    private readonly jwtService: JwtService,
    private readonly configService: ConfigService,
    private readonly cloudinaryService: CloudinaryService,
  ) {}

  private readonly logger = new Logger(UsersService.name);

  // Private helpers
  private signToken(userId: string): string {
    return this.jwtService.sign(
      { id: userId },
      { secret: this.configService.get<string>('JWT_SECRET') },
    );
  }

  // Local auth methods
  async register(
    dto: RegisterUserDto,
  ): Promise<{ success: boolean; token: string }> {
    const { name, email, password, phone } = dto;

    if (!name || !email || !password) {
      throw new BadRequestException('Missing details');
    }

    if (!isEmail(email)) {
      throw new BadRequestException('Enter a valid email');
    }

    if (password.length < 8) {
      throw new BadRequestException(
        'Enter a stronger password (min 8 characters)',
      );
    }

    const existingUser = await this.userModel.findOne({ email });
    if (existingUser) {
      throw new BadRequestException('Email already registered');
    }

    const salt = await bcrypt.genSalt(10);
    const hashedPassword = await bcrypt.hash(password, salt);

    const newUser = new this.userModel({
      name,
      email,
      password: hashedPassword,
      ...(phone ? { phone } : {}),
    });

    const savedUser = await newUser.save();

    const token = this.jwtService.sign(
      { id: savedUser._id },
      { secret: this.configService.get<string>('JWT_SECRET') },
    );

    return { success: true, token };
  }

  async login(dto: LoginUserDto): Promise<{ success: boolean; token: string }> {
    const { email, password } = dto;

    const user = await this.userModel.findOne({ email });

    if (!user) {
      throw new UnauthorizedException('User does not exist');
    }

    // If login method is OAuth, password will be empty
    if (!user.password) {
      throw new UnauthorizedException(
        'This account uses social login. Please sign in with your social provider.',
      );
    }

    const isMatch = await bcrypt.compare(password, user.password);
    if (!isMatch) {
      throw new UnauthorizedException('Invalid credentials');
    }

    return { success: true, token: this.signToken(user._id.toString()) };
  }

  async loginOAuth(profile: {
    name: string;
    email: string;
    image?: string;
    provider: string;
  }): Promise<{ success: boolean; token: string }> {
    const { name, email, image, provider } = profile;

    // Evita crear cuentas con email vacío (X sin users.email, MS sin mail/UPN,
    // Facebook sin email verificado, etc.). Aplica a todos los proveedores.
    if (!email) {
      this.logger.warn(`OAuth ${provider} login without email`);
      return { success: false, token: '' };
    }

    let user = await this.userModel.findOne({ email });

    if (!user) {
      // Contraseña aleatoria descartada: si se revierten las rutas del
      // proveedor, la cuenta sigue pudiendo recuperarse por email (reset).
      const recoveryPassword = await bcrypt.hash(
        randomBytes(32).toString('hex'),
        10,
      );
      user = await this.userModel.create({
        name,
        email,
        image: image ?? '',
        password: recoveryPassword,
      });
    }

    this.logger.log(`OAuth ${provider} login successful for user: ${user._id}`);

    return { success: true, token: this.signToken(user._id.toString()) };
  }

  async getProfile(
    userId: string,
  ): Promise<{ success: boolean; userData: UserDocument }> {
    const userData = await this.userModel.findById(userId).select('-password');

    if (!userData) {
      throw new UnauthorizedException('User not found');
    }

    return { success: true, userData };
  }

  async updateProfile(
    userId: string,
    dto: UpdateProfileUserDto,
    imageFile?: Express.Multer.File,
  ): Promise<{ success: boolean; message: string }> {
    const { name, phone, address, dob, gender } = dto;

    if (!name || !phone || !dob || !gender) {
      throw new BadRequestException('Data Missing');
    }

    await this.userModel.findByIdAndUpdate(userId, {
      name,
      phone,
      address: JSON.parse(address),
      dob,
      gender,
    });

    if (imageFile) {
      const imageUpload = await this.cloudinaryService.uploadImage(imageFile);
      await this.userModel.findByIdAndUpdate(userId, {
        image: imageUpload.secure_url,
      });
    }

    return { success: true, message: 'Profile updated successfully' };
  }
}
